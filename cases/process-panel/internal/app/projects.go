package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
)

type WorkingCopy struct {
	Directory     string         `json:"directory"`
	Components    []Component    `json:"components"`
	Suggestions   []Suggestion   `json:"suggestions"`
	ExternalStops []externalStop `json:"externalStops,omitempty"`
	StopError     string         `json:"stopError,omitempty"`
}
type Suggestion struct {
	Command    string              `json:"command"`
	Parameters *control.Parameters `json:"parameters,omitempty"`
	Compose    bool                `json:"compose,omitempty"`
}
type Project struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Copies []WorkingCopy `json:"copies"`
}
type Association struct {
	Identity  control.Identity `json:"identity"`
	Directory string           `json:"directory"`
}
type Projects struct {
	Projects     []Project     `json:"projects"`
	Watches      []string      `json:"watches"`
	Associations []Association `json:"associations"`
}
type projectStore interface {
	LoadProjects(context.Context) ([]byte, error)
	SaveProjects(context.Context, []byte) error
}
type projectRegistry struct {
	mu    sync.Mutex
	data  Projects
	store projectStore
	dirty bool
}

func (p *Panel) initProjects(settings ThemeStore) {
	p.projects.store, _ = settings.(projectStore)
	if p.projects.store != nil {
		raw, err := p.projects.store.LoadProjects(context.Background())
		if err == nil && len(raw) != 0 {
			err = json.Unmarshal(raw, &p.projects.data)
		}
		p.projectLoadError = err
	}
}
func (p *Panel) Projects() (Projects, error) {
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	var snapshot Projects
	raw, err := json.Marshal(p.projects.data)
	if err != nil {
		return snapshot, err
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return snapshot, err
	}
	for pi := range snapshot.Projects {
		for ci := range snapshot.Projects[pi].Copies {
			for i := range snapshot.Projects[pi].Copies[ci].Components {
				c := &snapshot.Projects[pi].Copies[ci].Components[i]
				if c.Identity.PID != 0 {
					c.Output, _ = p.manager.Logs(c.Identity)
				}
			}
		}
	}
	return snapshot, p.projectLoadError
}
func (p *Panel) changeProjects(change func(*Projects) error) error {
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	if p.projectLoadError != nil {
		return p.projectLoadError
	}
	raw, err := json.Marshal(p.projects.data)
	if err != nil {
		return err
	}
	var next Projects
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	if err := change(&next); err != nil {
		return err
	}
	return p.saveProjectsLocked(next)
}
func (p *Panel) saveProjectsLocked(next Projects) error {
	if p.projects.store != nil {
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := p.projects.store.SaveProjects(context.Background(), raw); err != nil {
			return err
		}
	}
	p.projects.data = next
	return nil
}
func directory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("enter an absolute directory path")
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("path must identify a directory")
	}
	return path, nil
}
func gitPath(ctx context.Context, path, option string) string {
	// Only read repository paths. A missing Git installation permits ordinary folders.
	out, err := exec.CommandContext(ctx, "git", "-C", path, "rev-parse", "--path-format=absolute", option).Output()
	if err != nil {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(strings.TrimRight(string(out), "\r\n"))
	if err != nil {
		return ""
	}
	return resolved
}
func suggestions(path string) []Suggestion {
	for _, file := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		if info, err := os.Stat(filepath.Join(path, file)); err == nil && !info.IsDir() {
			return []Suggestion{{Command: "docker compose up", Compose: true, Parameters: &control.Parameters{Executable: "docker", Args: []string{"compose", "up"}, Directory: path}}}
		}
	}
	return nil
}
func (s *Projects) addCopy(ctx context.Context, path string) *WorkingCopy {
	var common string
	if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
		common = gitPath(ctx, path, "--git-common-dir")
	}
	id := path
	if common != "" {
		id = common
	}
	if project := slices.IndexFunc(s.Projects, func(project Project) bool { return project.ID == id }); project >= 0 {
		if copy := s.copy(path); copy != nil {
			return copy
		}
		copies := &s.Projects[project].Copies
		*copies = append(*copies, WorkingCopy{Directory: path, Suggestions: suggestions(path)})
		return &(*copies)[len(*copies)-1]
	}
	name := filepath.Base(path)
	if filepath.Base(common) == ".git" {
		name = filepath.Base(filepath.Dir(common))
	}
	s.Projects = append(s.Projects, Project{ID: id, Name: name, Copies: []WorkingCopy{{Directory: path, Suggestions: suggestions(path)}}})
	return &s.Projects[len(s.Projects)-1].Copies[0]
}
func (s *Projects) copy(path string) *WorkingCopy {
	for i := range s.Projects {
		for j := range s.Projects[i].Copies {
			copy := &s.Projects[i].Copies[j]
			if copy.Directory == path {
				return copy
			}
		}
	}
	return nil
}
func (p *Panel) AddProject(ctx context.Context, path string, identity control.Identity) error {
	var found Process
	if identity != (control.Identity{}) {
		processes, err := p.processes.List(ctx)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(processes, func(proc Process) bool { return processID(proc) == identity && proc.StartedAt > 0 })
		if index < 0 {
			return errors.New("process is no longer available")
		}
		found = processes[index]
		if path == "" {
			path = found.WorkingDirectory
		}
	}
	var parameters *control.Parameters
	if source, ok := p.processes.(interface {
		LaunchParameters(context.Context, control.Identity, string) *control.Parameters
	}); ok && found.PID > 0 {
		parameters = source.LaunchParameters(ctx, identity, found.WorkingDirectory)
	}
	path, err := directory(path)
	if err != nil {
		return err
	}
	if identity != (control.Identity{}) {
		if root := gitPath(ctx, path, "--show-toplevel"); root != "" {
			path = root
		}
	}
	return p.changeProjects(func(s *Projects) error {
		copy := s.addCopy(ctx, path)
		if found.PID > 0 {
			s.associate(Association{Identity: identity, Directory: path})
			if found.Command != "" && !slices.ContainsFunc(copy.Suggestions, func(s Suggestion) bool { return s.Command == found.Command }) {
				copy.Suggestions = append(copy.Suggestions, Suggestion{Command: found.Command, Parameters: parameters})
			}
		}
		return nil
	})
}
func processID(p Process) control.Identity {
	return control.Identity{PID: p.PID, StartedAt: p.StartedAt}
}
func (s *Projects) associate(value Association) {
	i := slices.IndexFunc(s.Associations, func(a Association) bool { return a.Identity == value.Identity })
	if i < 0 {
		s.Associations = append(s.Associations, value)
		return
	}
	s.Associations[i] = value
}
func (p *Panel) AssociateProject(value Association) error {
	if value.Identity.PID <= 0 || value.Identity.StartedAt <= 0 {
		return control.ErrIdentity
	}
	return p.changeProjects(func(s *Projects) error {
		if value.Directory != "" && s.copy(value.Directory) == nil {
			return errors.New("working copy is not saved")
		}
		s.associate(value)
		return nil
	})
}
func (p *Panel) WatchProjects(path string) error {
	path, err := directory(path)
	if err != nil {
		return err
	}
	return p.changeProjects(func(s *Projects) error {
		if !slices.Contains(s.Watches, path) {
			s.Watches = append(s.Watches, path)
		}
		return s.discover(context.Background(), path)
	})
}
func (s *Projects) discover(ctx context.Context, parent string) error {
	children, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	for _, child := range children {
		if !child.IsDir() || strings.HasPrefix(child.Name(), ".") {
			continue
		}
		path := filepath.Join(parent, child.Name())
		if s.copy(path) != nil {
			continue
		}
		for _, marker := range []string{".git", "package.json", "go.mod", "Cargo.toml", "pyproject.toml", "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
			if _, err := os.Stat(filepath.Join(path, marker)); err == nil {
				s.addCopy(ctx, path)
				break
			}
		}
	}
	return nil
}
func within(path, root string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
func (p *Panel) applyProjects(snapshot []Process) {
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	p.projects.data.applyAssociations(snapshot)
}

func (s *Projects) applyAssociations(snapshot []Process) {
	for i := range snapshot {
		proc := &snapshot[i]
		var selected string
		if index := slices.IndexFunc(s.Associations, func(a Association) bool { return a.Identity == processID(*proc) }); index >= 0 {
			selected = s.Associations[index].Directory
			proc.ProjectAssociation = "confirmed"
		}
		for _, project := range s.Projects {
			for _, copy := range project.Copies {
				if proc.ProjectAssociation == "confirmed" {
					if copy.Directory == selected {
						proc.Project, proc.WorkingCopy = project.Name, selected
					}
				} else if len(copy.Directory) > len(proc.WorkingCopy) && within(proc.WorkingDirectory, copy.Directory) {
					proc.Project, proc.WorkingCopy = project.Name, copy.Directory
				}
			}
		}
	}
}
func (p *Panel) refreshProjects(ctx context.Context) error {
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	if p.projectLoadError != nil {
		return p.projectLoadError
	}
	next := p.projects.data
	next.Projects = slices.Clone(next.Projects)
	copies := 0
	for i := range next.Projects {
		next.Projects[i].Copies = slices.Clone(next.Projects[i].Copies)
		copies += len(next.Projects[i].Copies)
	}
	var scanErrors error
	for _, parent := range next.Watches {
		if err := next.discover(ctx, parent); err != nil {
			scanErrors = errors.Join(scanErrors, fmt.Errorf("scan %s: %w", parent, err))
		}
	}
	for _, project := range next.Projects {
		copies -= len(project.Copies)
	}
	if copies != 0 {
		scanErrors = errors.Join(scanErrors, p.saveProjectsLocked(next))
	}
	return scanErrors
}
