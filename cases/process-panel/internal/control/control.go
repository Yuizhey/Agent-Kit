package control

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

var ErrForbidden = errors.New("process is not eligible for this action")
var ErrIdentity = errors.New("process identity changed or is unavailable")
var ErrProjectReview = errors.New("review the affected processes in Projects before stopping or restarting this component")
var ErrParameters = errors.New("executable and working directory are required")

type Identity struct {
	PID       int32 `json:"pid"`
	StartedAt int64 `json:"startedAt"`
}
type Parameters struct {
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Directory  string   `json:"directory"`
}
type Entry struct {
	Identity          Identity   `json:"identity"`
	Parameters        Parameters `json:"parameters"`
	PanelLaunched     bool       `json:"panelLaunched"`
	OutputAvailable   bool       `json:"outputAvailable"`
	Running           bool       `json:"running"`
	ProjectGroup      bool       `json:"projectGroup"`
	GracefulAvailable bool       `json:"gracefulAvailable"`
}
type StoredProcess struct {
	Parameters    Parameters
	PanelLaunched bool
	ProjectGroup  bool
}
type Store interface {
	SaveProcess(context.Context, Identity, StoredProcess) error
	LoadProcesses(context.Context) (map[Identity]StoredProcess, error)
}
type buffer struct {
	mu   sync.Mutex
	data []byte
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > 1<<20 {
		b.data = append([]byte(nil), b.data[len(b.data)-(1<<20):]...)
	}
	return len(p), nil
}
func (b *buffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return string(b.data) }

type record struct {
	params        Parameters
	panelLaunched bool
	output        *buffer
	running       bool
	intentional   bool
	projectGroup  bool
}
type Manager struct {
	operation       sync.Mutex
	mu              sync.Mutex
	items           map[Identity]*record
	discoveredStops map[Identity]time.Time
	store           Store
	systemService   func(int32) (bool, error)
}

func New(store Store) *Manager {
	return NewWithServiceLookup(store, isSystemService)
}

func NewWithServiceLookup(store Store, lookup func(int32) (bool, error)) *Manager {
	m := &Manager{items: map[Identity]*record{}, discoveredStops: map[Identity]time.Time{}, store: store, systemService: lookup}
	if store != nil {
		if saved, err := store.LoadProcesses(context.Background()); err == nil {
			for id, p := range saved {
				if _, err := inspect(id); err == nil {
					m.items[id] = &record{params: p.Parameters, panelLaunched: p.PanelLaunched, projectGroup: p.ProjectGroup, running: true}
				}
			}
		}
	}
	return m
}
func inspect(id Identity) (*process.Process, error) {
	if id.PID <= 1 || id.StartedAt <= 0 {
		return nil, ErrIdentity
	}
	p, err := process.NewProcess(id.PID)
	if err != nil {
		return nil, ErrIdentity
	}
	started, err := p.CreateTime()
	if err != nil || started != id.StartedAt {
		return nil, ErrIdentity
	}
	return p, nil
}
func protected(id Identity) bool {
	pid := id.PID
	if pid == int32(os.Getpid()) || pid <= 1 {
		return true
	}
	ownPID := int32(os.Getpid())
	// A direct child cannot be an ancestor of the panel.
	if parent, err := parentOf(pid); err == nil && parent == ownPID {
		if own, err := process.NewProcess(ownPID); err == nil {
			if started, err := own.CreateTime(); err == nil && started < id.StartedAt {
				return false
			}
		}
	}
	current := ownPID
	for current > 1 {
		parent, err := parentOf(current)
		if err != nil {
			return true
		}
		if parent <= 0 {
			return false
		}
		if parent == pid {
			return true
		}
		if parent == current {
			return true
		}
		current = parent
	}
	return false
}

func (m *Manager) eligible(id Identity) error {
	p, err := inspect(id)
	if err != nil {
		return err
	}
	if protected(id) {
		return fmt.Errorf("%w: protected process or unavailable ancestry", ErrForbidden)
	}
	system, err := m.systemService(id.PID)
	if err != nil {
		return fmt.Errorf("%w: cannot inspect system services", ErrForbidden)
	}
	if system {
		return fmt.Errorf("%w: system service", ErrForbidden)
	}
	owner, err := p.Username()
	if err != nil || owner == "" {
		return fmt.Errorf("%w: owner unavailable", ErrForbidden)
	}
	me, err := user.Current()
	if err != nil || !strings.EqualFold(owner, me.Username) {
		return fmt.Errorf("%w: different owner", ErrForbidden)
	}
	if runtime.GOOS != "windows" {
		uids, e := p.Uids()
		if e != nil || len(uids) == 0 || uids[0] == 0 {
			return fmt.Errorf("%w: privileged or unknown user", ErrForbidden)
		}
	}
	executable, err := p.Exe()
	if err != nil || executable == "" {
		return ErrForbidden
	}
	if resolved, e := filepath.EvalSymlinks(executable); e == nil {
		executable = resolved
	}
	path := strings.ToLower(filepath.ToSlash(executable))
	for _, prefix := range []string{"/system/", "/usr/libexec/", "/usr/lib/systemd/", "/usr/sbin/", "/sbin/"} {
		if strings.HasPrefix(path, prefix) {
			return ErrForbidden
		}
	}
	if systemRoot := os.Getenv("SystemRoot"); systemRoot != "" && strings.HasPrefix(path, strings.ToLower(filepath.ToSlash(systemRoot))+"/") {
		return ErrForbidden
	}
	if strings.Contains(path, ".app/") {
		return ErrForbidden
	}
	if home, e := os.UserHomeDir(); e == nil {
		homePath := strings.ToLower(filepath.ToSlash(home))
		for _, suffix := range []string{"/library/", "/applications/", "/appdata/local/microsoft/", "/appdata/roaming/microsoft/"} {
			if strings.HasPrefix(path, homePath+suffix) {
				return ErrForbidden
			}
		}
	}
	name, err := p.Name()
	if err != nil {
		return ErrForbidden
	}
	name = strings.ToLower(strings.TrimSuffix(filepath.Base(name), ".exe"))
	allowed := name == "node" || name == "ruby" || name == "java" || name == "go" || name == "cargo" || strings.HasPrefix(name, "python") || strings.HasPrefix(name, "process-fixture") || strings.HasPrefix(name, "worker")
	// A user-built executable can have any name. Executables in OS directories
	// must match a supported development runtime.
	systemBinary := false
	for _, prefix := range []string{"/usr/bin/", "/bin/", "/usr/lib/", "/applications/"} {
		if strings.HasPrefix(path, prefix) {
			systemBinary = true
		}
	}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(key); root != "" && strings.HasPrefix(path, strings.ToLower(filepath.ToSlash(root))+"/") {
			systemBinary = true
		}
	}
	if !systemBinary {
		allowed = true
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}
func ValidateParameters(p Parameters) error {
	if strings.TrimSpace(p.Executable) == "" || strings.TrimSpace(p.Directory) == "" {
		return ErrParameters
	}
	info, err := os.Stat(p.Directory)
	if err != nil || !info.IsDir() {
		return ErrParameters
	}
	if _, err = resolveExecutable(p); err != nil {
		return ErrParameters
	}
	return nil
}
func resolveExecutable(p Parameters) (string, error) {
	executable := p.Executable
	if !filepath.IsAbs(executable) && filepath.Base(executable) != executable {
		executable = filepath.Join(p.Directory, executable)
	}
	return exec.LookPath(executable)
}

func (m *Manager) save(id Identity, p Parameters, panelLaunched, projectGroup bool) error {
	if m.store != nil {
		return m.store.SaveProcess(context.Background(), id, StoredProcess{Parameters: p, PanelLaunched: panelLaunched, ProjectGroup: projectGroup})
	}
	return nil
}
func (m *Manager) Entries() []Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Entry, 0, len(m.items))
	for id, r := range m.items {
		_, err := inspect(id)
		out = append(out, Entry{id, r.params, r.panelLaunched, r.output != nil, r.running && err == nil, r.projectGroup, runtime.GOOS != "windows" || r.output != nil})
	}
	return out
}
func (m *Manager) adopt(id Identity) error {
	if err := m.eligible(id); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[id]; ok {
		return nil
	}
	if err := m.save(id, Parameters{}, false, false); err != nil {
		return err
	}
	m.items[id] = &record{running: true}
	return nil
}
func (m *Manager) saveParameters(id Identity, p Parameters) error {
	if err := ValidateParameters(p); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.items[id]
	if !ok {
		return ErrForbidden
	}
	if _, err := inspect(id); err != nil {
		return err
	}
	if err := m.save(id, p, r.panelLaunched, r.projectGroup); err != nil {
		return err
	}
	r.params = p
	return nil
}
func (m *Manager) launch(p Parameters, projectGroup bool) (Identity, error) {
	if err := ValidateParameters(p); err != nil {
		return Identity{}, err
	}
	out := &buffer{}
	executable, err := resolveExecutable(p)
	if err != nil {
		return Identity{}, err
	}
	cmd := exec.Command(executable, p.Args...)
	if projectGroup {
		prepareProjectCommand(cmd)
		cmd.WaitDelay = time.Second
	} else {
		prepareCommand(cmd)
	}
	cmd.Dir = p.Directory
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "CODEX_THREAD_ID", "CLAUDE_CODE_SESSION_ID":
		default:
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		return Identity{}, err
	}
	proc, err := process.NewProcess(int32(cmd.Process.Pid))
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return Identity{}, err
	}
	started, err := proc.CreateTime()
	if err != nil || started <= 0 {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return Identity{}, ErrIdentity
	}
	id := Identity{int32(cmd.Process.Pid), started}
	if err := m.save(id, p, true, projectGroup); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return Identity{}, err
	}
	m.mu.Lock()
	m.items[id] = &record{params: p, panelLaunched: true, output: out, running: true, projectGroup: projectGroup}
	m.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		m.mu.Lock()
		if r := m.items[id]; r != nil {
			r.running = false
		}
		m.mu.Unlock()
	}()
	return id, nil
}

// State reports whether a managed identity remains alive and whether it was stopped deliberately.
func (m *Manager) State(id Identity) (running, intentional bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	record := m.items[id]
	if record == nil {
		return false, time.Now().Before(m.discoveredStops[id])
	}
	if record.running {
		_, err := inspect(id)
		running = err == nil
	}
	return running, record.intentional
}

func (m *Manager) checkStopProtection(id Identity, panelLaunched bool) error {
	if protected(id) {
		return fmt.Errorf("%w: protected process or unavailable ancestry", ErrForbidden)
	}
	service, err := m.systemService(id.PID)
	if err != nil {
		return fmt.Errorf("%w: cannot inspect system services", ErrForbidden)
	}
	if service && !(panelLaunched && samePanelService(id.PID)) {
		return fmt.Errorf("%w: system service", ErrForbidden)
	}
	return nil
}

func (m *Manager) GroupStopAllowed(id Identity) bool {
	m.mu.Lock()
	record := m.items[id]
	launched := record != nil && record.panelLaunched
	m.mu.Unlock()
	return record != nil && m.checkStopProtection(id, launched) == nil
}

func (m *Manager) stop(id Identity, force, confirmed bool) (stopErr error) {
	m.mu.Lock()
	record, managed := m.items[id]
	panelLaunched := managed && record.panelLaunched
	gracefulAvailable := !managed || runtime.GOOS != "windows" || record.output != nil
	exited := managed && !record.running
	m.mu.Unlock()
	if exited {
		return ErrIdentity
	}
	if _, err := inspect(id); err != nil {
		return err
	}
	if err := m.checkStopProtection(id, panelLaunched); err != nil {
		return err
	}
	if !managed {
		if !confirmed {
			return ErrForbidden
		}
		if err := m.eligible(id); err != nil {
			return err
		}
	}
	p, err := inspect(id)
	if err != nil {
		return err
	}
	if managed {
		m.mu.Lock()
		wasIntentional := record.intentional
		record.intentional = true
		m.mu.Unlock()
		defer func() {
			if stopErr == nil {
				return
			}
			m.mu.Lock()
			record.intentional = wasIntentional
			m.mu.Unlock()
		}()
	}
	if managed && record.projectGroup && (force || gracefulAvailable) {
		return signalProject(p, force)
	}
	if force {
		if !managed {
			return ErrForbidden
		}
		return p.Kill()
	}
	if !managed {
		m.mu.Lock()
		now := time.Now()
		maps.DeleteFunc(m.discoveredStops, func(_ Identity, expires time.Time) bool {
			return !now.Before(expires)
		})
		m.discoveredStops[id] = now.Add(time.Hour)
		err := p.Terminate()
		if err != nil {
			delete(m.discoveredStops, id)
		}
		m.mu.Unlock()
		return err
	}
	if !gracefulAvailable {
		return errors.New("graceful stop is unavailable for this process on Windows")
	}
	return gracefulStop(p)
}
func (m *Manager) restart(id Identity, p Parameters, force bool) (Identity, error) {
	m.mu.Lock()
	r, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return Identity{}, ErrForbidden
	}
	if r.projectGroup {
		m.mu.Unlock()
		return Identity{}, ErrProjectReview
	}
	if p.Executable == "" && p.Directory == "" {
		p = r.params
	}
	m.mu.Unlock()
	if err := ValidateParameters(p); err != nil {
		return Identity{}, err
	}
	if err := m.saveParameters(id, p); err != nil {
		return Identity{}, err
	}
	if err := m.stop(id, force, false); err != nil {
		return Identity{}, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := inspect(id); err != nil && !m.ProjectGroupAlive(id) {
			return m.launch(p, r.projectGroup)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return Identity{}, fmt.Errorf("process did not exit after graceful stop")
}
func (m *Manager) Logs(id Identity) (string, bool) {
	m.mu.Lock()
	r, ok := m.items[id]
	var out *buffer
	if ok {
		out = r.output
	}
	m.mu.Unlock()
	if out == nil {
		return "", false
	}
	return out.String(), true
}

// Eligible reports whether an individually confirmed stop can target this process.
func (m *Manager) Eligible(id Identity) bool { return m.eligible(id) == nil }

// Serialize actions so concurrent requests cannot restart or stop the same process twice.
func (m *Manager) Adopt(id Identity) error {
	m.operation.Lock()
	defer m.operation.Unlock()
	return m.adopt(id)
}
func (m *Manager) Save(id Identity, p Parameters) error {
	m.operation.Lock()
	defer m.operation.Unlock()
	return m.saveParameters(id, p)
}
func (m *Manager) Launch(p Parameters) (Identity, error) {
	m.operation.Lock()
	defer m.operation.Unlock()
	return m.launch(p, false)
}
func (m *Manager) LaunchProject(p Parameters) (Identity, error) {
	m.operation.Lock()
	defer m.operation.Unlock()
	return m.launch(p, true)
}

// ProjectGroupAlive also checks children after a project command exits.
func (m *Manager) ProjectGroupAlive(id Identity) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	record := m.items[id]
	return record != nil && record.projectGroup && projectGroupAlive(id.PID)
}

func (m *Manager) Stop(id Identity, force, confirmed bool) error {
	m.operation.Lock()
	defer m.operation.Unlock()
	return m.stop(id, force, confirmed)
}

// StopIndividual accepts only actions that target one process.
func (m *Manager) StopIndividual(id Identity, force, confirmed bool) error {
	m.operation.Lock()
	defer m.operation.Unlock()
	m.mu.Lock()
	record := m.items[id]
	projectGroup := record != nil && record.projectGroup
	m.mu.Unlock()
	if projectGroup {
		return ErrProjectReview
	}
	return m.stop(id, force, confirmed)
}

// StopReviewed verifies process-group membership under the action lock.
func (m *Manager) StopReviewed(id Identity, force bool, members string) error {
	m.operation.Lock()
	defer m.operation.Unlock()
	m.mu.Lock()
	record := m.items[id]
	m.mu.Unlock()
	if record == nil {
		return ErrForbidden
	}
	if record.projectGroup && !ReviewedStopForcesPID {
		pids, err := process.Pids()
		if err != nil {
			return err
		}
		var actual []int32
		for _, pid := range pids {
			if pid != id.PID && ProcessGroup(pid) == id.PID {
				actual = append(actual, pid)
			}
		}
		if GroupRevision(actual) != members {
			return errors.New("process group changed. Review the current list")
		}
		for _, member := range m.Entries() {
			if member.Running && slices.Contains(actual, member.Identity.PID) {
				return errors.New("stop the independently managed group member first")
			}
		}
	}
	return m.stop(id, force, false)
}

func GroupRevision(members []int32) string {
	slices.Sort(members)
	return fmt.Sprint(members)
}

func (m *Manager) Restart(id Identity, p Parameters) (Identity, error) {
	m.operation.Lock()
	defer m.operation.Unlock()
	return m.restart(id, p, false)
}
func (m *Manager) ForceRestart(id Identity, p Parameters) (Identity, error) {
	m.operation.Lock()
	defer m.operation.Unlock()
	return m.restart(id, p, true)
}
