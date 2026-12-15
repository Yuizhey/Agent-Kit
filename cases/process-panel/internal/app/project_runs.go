package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/compose"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/workspace"
)

type Component struct {
	Name         string             `json:"name"`
	Parameters   control.Parameters `json:"parameters"`
	Compose      bool               `json:"compose"`
	Dependencies []string           `json:"dependencies"`
	ReadyPort    uint16             `json:"readyPort"`
	AutoRecover  bool               `json:"autoRecover"`
	ComponentRun
}
type ComponentRun struct {
	GroupStopRevision   string           `json:"groupStopRevision,omitempty"`
	ComposeScope        string           `json:"composeScope,omitempty"`
	ComposeExisting     []string         `json:"composeExisting,omitempty"`
	ComposeStopRevision string           `json:"composeStopRevision,omitempty"`
	Status              string           `json:"status,omitempty"`
	Identity            control.Identity `json:"identity"`
	Attempts            int              `json:"attempts"`
	Error               string           `json:"error,omitempty"`
	Output              string           `json:"output,omitempty"`
	ChangedAt           time.Time        `json:"changedAt"`
	RetryAfterStop      bool             `json:"retryAfterStop,omitempty"`
	Restart             bool             `json:"restart,omitempty"`
}

func (r ComponentRun) stopPending() bool {
	return r.Status == "stop requested" || r.Status == "stopping"
}

type ProjectAction struct {
	Directory string       `json:"directory"`
	Component string       `json:"component,omitempty"`
	Preview   []StopTarget `json:"preview"`
}
type StopTarget struct {
	Name          string           `json:"name"`
	Identity      control.Identity `json:"identity"`
	Containers    string           `json:"containers,omitempty"`
	Revision      string           `json:"revision,omitempty"`
	Members       string           `json:"members,omitempty"`
	GroupRevision string           `json:"groupRevision,omitempty"`
}

func (p *Panel) SaveComponents(path string, components []Component) error {
	return p.changeProjects(func(s *Projects) error {
		copy := s.copy(path)
		if copy == nil {
			return errors.New("working copy is not saved")
		}
		names := map[string]*Component{}
		for i := range components {
			c := &components[i]
			if c.Name == "" || names[c.Name] != nil {
				return errors.New("component names must be nonempty and unique")
			}
			names[c.Name] = c
			c.ComponentRun = ComponentRun{}
			if c.Parameters.Directory == "" {
				c.Parameters.Directory = path
			}
			actual, err := workspace.Directory(c.Parameters.Directory)
			if err != nil || !workspace.Contains(actual, path) {
				return fmt.Errorf("%s: launch directory must be inside the working copy", c.Name)
			}
			c.Parameters.Directory = actual
			if c.Parameters.Executable == "" {
				return errors.New("enter an executable for each component")
			}
			if c.Compose && !compose.Foreground(c.Parameters) {
				return errors.New("use a foreground Docker Compose up command without a project name override")
			}
			if c.Compose && (len(c.Dependencies) != 0 || c.ReadyPort != 0 || c.AutoRecover) {
				return errors.New("Compose uses its own readiness and recovery settings")
			}
			if old := component(copy, c.Name); old != nil {
				c.ComponentRun = old.ComponentRun
			}
		}
		for _, old := range copy.Components {
			if names[old.Name] != nil {
				continue
			}
			running, _ := p.manager.State(old.Identity)
			if running || p.manager.ProjectGroupAlive(old.Identity) || old.Restart || old.stopPending() || old.Status == "queued" || old.Status == "starting" || old.Status == "recovering" {
				return fmt.Errorf("stop %s before removing it", old.Name)
			}
		}
		checked := map[string]bool{}
		active := map[string]bool{}
		for _, c := range components {
			if err := checkDependencies(c.Name, active, checked, names); err != nil {
				return err
			}
		}
		copy.Components = components
		return nil
	})
}

func component(copy *WorkingCopy, name string) *Component {
	index := slices.IndexFunc(copy.Components, func(c Component) bool { return c.Name == name })
	if index < 0 {
		return nil
	}
	return &copy.Components[index]
}

func checkDependencies(name string, active, checked map[string]bool, names map[string]*Component) error {
	if checked[name] {
		return nil
	}
	if active[name] {
		return fmt.Errorf("dependency cycle involving %s", name)
	}
	active[name] = true
	defer delete(active, name)
	for _, dependency := range names[name].Dependencies {
		if names[dependency] == nil {
			return fmt.Errorf("unknown dependency %s", dependency)
		}
		if names[dependency].Compose {
			return errors.New("declare Compose service dependencies in the Compose file")
		}
		if err := checkDependencies(dependency, active, checked, names); err != nil {
			return err
		}
	}
	checked[name] = true
	return nil
}

type externalStop struct {
	StopTarget
	RequestedAt time.Time `json:"requestedAt"`
}

func (p *Panel) StopPreview(ctx context.Context, path string) ([]StopTarget, error) {
	snapshot, err := p.processes.List(ctx)
	if err != nil {
		return nil, err
	}
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	copy := p.projects.data.copy(path)
	if copy == nil {
		return nil, errors.New("working copy is not saved")
	}
	return p.stopTargets(ctx, &p.projects.data, copy, snapshot)
}

func (p *Panel) stopTargets(ctx context.Context, s *Projects, copy *WorkingCopy, snapshot []Process) ([]StopTarget, error) {
	composeTargets, err := p.reviewComposeStop(ctx, s, copy)
	if err != nil {
		return nil, err
	}
	tracked := map[control.Identity]bool{}
	for _, project := range s.Projects {
		for _, workingCopy := range project.Copies {
			for _, c := range workingCopy.Components {
				tracked[c.Identity] = true
			}
		}
	}
	s.applyAssociations(snapshot)
	entries := p.managedEntries()
	groups := processGroups(snapshot, entries)
	sharedProcesses := map[control.Identity]bool{}
	for _, proc := range snapshot {
		sharedProcesses[processID(proc)] = (StopScope{Kind: "copy", Value: copy.Directory}).otherCopy(proc.Memberships)
	}
	targets := []StopTarget{}
	for _, c := range copy.Components {
		group := groups[c.Identity]
		if running, _ := p.manager.State(c.Identity); running && !sharedProcesses[c.Identity] &&
			group.unavailable == "" && p.manager.GroupStopAllowed(c.Identity) {
			target, reviewed := composeTargets[c.Identity]
			if !reviewed {
				target = StopTarget{Name: c.Name, Identity: c.Identity}
			}
			target.Members = strings.Join(group.names, ", ")
			target.GroupRevision = control.GroupRevision(group.pids)
			targets = append(targets, target)
		}
	}
	for _, proc := range snapshot {
		id := processID(proc)
		if tracked[id] || sharedProcesses[id] || !slices.ContainsFunc(proc.Memberships, func(m Membership) bool {
			return m.Confirmed && m.Directory == copy.Directory
		}) {
			continue
		}
		if running, _ := p.manager.State(id); running && p.manager.GroupStopAllowed(id) {
			targets = append(targets, StopTarget{Name: proc.Name, Identity: id})
		}
	}
	slices.SortFunc(targets, func(a, b StopTarget) int {
		if a.Identity.PID < b.Identity.PID {
			return -1
		}
		if a.Identity.PID > b.Identity.PID {
			return 1
		}
		return 0
	})
	return targets, nil
}

// A foreground Compose runner can stop all services when signaled.
func (p *Panel) reviewComposeStop(ctx context.Context, s *Projects, copy *WorkingCopy) (map[control.Identity]StopTarget, error) {
	targets := map[control.Identity]StopTarget{}
	for _, component := range copy.Components {
		running, _ := p.manager.State(component.Identity)
		if !component.Compose || !running {
			continue
		}
		target, err := p.composeStopTarget(ctx, s, copy.Directory, component)
		if err != nil {
			return nil, err
		}
		targets[component.Identity] = target
	}
	return targets, nil
}

func (p *Panel) composeStopTarget(ctx context.Context, s *Projects, directory string, component Component) (StopTarget, error) {
	inventory := p.docker.Inventory(ctx)
	if inventory.DockerError != "" || component.ComposeScope != "" && inventory.Scope != component.ComposeScope {
		return StopTarget{}, errors.New("cannot review the running Compose containers")
	}
	owner := composeComponent{directory, component}
	var names, identities []string
	for _, container := range inventory.Containers {
		if container.Group != compose.ProjectName(directory) || container.State == "exited" || container.State == "created" {
			continue
		}
		config := s.Containers[inventory.Scope][container.ID]
		if !config.Managed && !owner.manages(inventory, container) {
			return StopTarget{}, fmt.Errorf("manage %s before restarting the working copy", container.Name)
		}
		for _, assigned := range config.Directories {
			if assigned != directory {
				return StopTarget{}, fmt.Errorf("%s is used by another working copy. Review individual containers in the group stop", container.Name)
			}
		}
		names = append(names, container.Name)
		identities = append(identities, container.ID)
	}
	slices.Sort(names)
	slices.Sort(identities)
	revision := sha256.Sum256([]byte(inventory.Scope + ":" + strings.Join(identities, ":")))
	return StopTarget{Name: component.Name, Identity: component.Identity,
		Containers: strings.Join(names, ", "), Revision: fmt.Sprintf("%x", revision)}, nil
}

func (p *Panel) RunProject(ctx context.Context, action string, request ProjectAction) error {
	var snapshot []Process
	if action == "stop" || action == "restart" || action == "retry" {
		var err error
		snapshot, err = p.processes.List(ctx)
		if err != nil {
			return err
		}
	}
	return p.changeProjects(func(s *Projects) error {
		copy := s.copy(request.Directory)
		if copy == nil {
			return errors.New("working copy is not saved")
		}
		switch action {
		case "start", "restart":
			if len(copy.Components) == 0 {
				return errors.New("save a launch command first")
			}
			if action == "restart" {
				for _, c := range copy.Components {
					if err := control.ValidateParameters(c.Parameters); err != nil {
						return fmt.Errorf("%s: %w", c.Name, err)
					}
				}
			}
		case "stop":
		case "retry":
			c := component(copy, request.Component)
			if c == nil || (c.Status != "failed" && c.Status != "blocked") {
				return errors.New("select a failed or blocked component")
			}
			if running, _ := p.manager.State(c.Identity); running {
				targets, err := p.stopTargets(ctx, s, copy, snapshot)
				if err != nil {
					return err
				}
				index := slices.IndexFunc(targets, func(target StopTarget) bool { return target.Identity == c.Identity })
				if index < 0 || !slices.Equal(request.Preview, targets[index:index+1]) {
					return errors.New("review the failed process before retrying")
				}
				target := targets[index]
				if err := control.ValidateParameters(c.Parameters); err != nil {
					return err
				}
				c.ComposeStopRevision, c.GroupStopRevision = target.Revision, target.GroupRevision
				c.Status, c.Error, c.Attempts, c.ChangedAt, c.Restart, c.RetryAfterStop = "stop requested", "", 0, time.Now(), true, false
				copy.StopError = ""
				return nil
			}
			if p.manager.ProjectGroupAlive(c.Identity) {
				return errors.New("child processes from the previous launch are still running")
			}
			c.ComponentRun = ComponentRun{Status: "queued", ChangedAt: time.Now()}
			return nil
		default:
			return errors.New("unknown project action")
		}
		if action != "start" {
			targets, err := p.stopTargets(ctx, s, copy, snapshot)
			if err != nil {
				return err
			}
			if request.Preview == nil || !slices.Equal(request.Preview, targets) {
				return errors.New("review the current stop preview before confirming")
			}
			if len(copy.ExternalStops) != 0 {
				return errors.New("a stop is already in progress")
			}
			copy.StopError = ""
			for _, target := range request.Preview {
				if !slices.ContainsFunc(copy.Components, func(c Component) bool { return c.Identity == target.Identity }) {
					copy.ExternalStops = append(copy.ExternalStops, externalStop{StopTarget: target})
				}
			}
		}
		for i := range copy.Components {
			c := &copy.Components[i]
			running, _ := p.manager.State(c.Identity)
			if action == "start" {
				if !running && !p.manager.ProjectGroupAlive(c.Identity) && !c.stopPending() {
					c.ComponentRun = ComponentRun{Status: "queued", ChangedAt: time.Now()}
				}
				continue
			}
			reviewed := slices.IndexFunc(request.Preview, func(target StopTarget) bool { return target.Identity == c.Identity })
			if running && reviewed < 0 {
				continue
			}
			if reviewed >= 0 {
				c.ComposeStopRevision = request.Preview[reviewed].Revision
				c.GroupStopRevision = request.Preview[reviewed].GroupRevision
			}
			c.Status, c.Error, c.Attempts, c.ChangedAt = "stopped", "", 0, time.Now()
			c.Restart, c.RetryAfterStop = action == "restart", false
			switch {
			case running:
				c.Status = "stop requested"
			case p.manager.ProjectGroupAlive(c.Identity):
				c.Status, c.Error, c.Restart = "stop failed", "child processes from the previous launch are still running", false
			}
		}
		return nil
	})
}

func (p *Panel) MonitorProjects(ctx context.Context) {
	runs := time.NewTicker(250 * time.Millisecond)
	folders := time.NewTicker(3 * time.Second)
	defer runs.Stop()
	defer folders.Stop()
	if err := p.refreshProjects(ctx); err != nil {
		log.Printf("discover projects: %v", err)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-folders.C:
			if err := p.refreshProjects(ctx); err != nil {
				log.Printf("discover projects: %v", err)
			}
		case now := <-runs.C:
			if err := p.advanceProjects(now); err != nil {
				log.Printf("update projects: %v", err)
			}
		}
	}
}

func (p *Panel) advanceProjects(now time.Time) error {
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	if p.projectLoadError != nil {
		return p.projectLoadError
	}
	changed := false
	for i := range p.projects.data.Projects {
		for j := range p.projects.data.Projects[i].Copies {
			copy := &p.projects.data.Projects[i].Copies[j]
			if p.advanceExternalStops(copy, now) {
				changed = true
			}
			stopPending := len(copy.ExternalStops) > 0
			for k := range copy.Components {
				c := &copy.Components[k]
				if c.stopPending() {
					stopPending = true
				}
				if p.advanceComponent(copy, c, now, stopPending) {
					changed = true
				}
			}
		}
	}
	if changed {
		p.projects.dirty = true
	}
	if !p.projects.dirty {
		return nil
	}
	if err := p.saveProjectsLocked(p.projects.data); err != nil {
		return err
	}
	p.projects.dirty = false
	return nil
}

func (p *Panel) advanceExternalStops(copy *WorkingCopy, now time.Time) bool {
	changed := false
	copy.ExternalStops = slices.DeleteFunc(copy.ExternalStops, func(stop externalStop) bool {
		if running, _ := p.manager.State(stop.Identity); !running {
			changed = true
			return true
		}
		return false
	})
	for i := range copy.ExternalStops {
		stop := &copy.ExternalStops[i]
		var err error
		if stop.RequestedAt.IsZero() {
			changed = true
			stop.RequestedAt = now
			err = p.manager.Stop(stop.Identity, false, false)
		} else if now.Sub(stop.RequestedAt) >= 5*time.Second {
			err = errors.New("process did not exit after graceful stop")
		}
		if err != nil {
			copy.StopError = fmt.Sprintf("stop %s (PID %d): %v", stop.Name, stop.Identity.PID, err)
			stop.Identity = control.Identity{}
			changed = true
		}
	}
	copy.ExternalStops = slices.DeleteFunc(copy.ExternalStops, func(stop externalStop) bool { return stop.Identity.PID == 0 })
	return changed
}

func (p *Panel) advanceComponent(copy *WorkingCopy, c *Component, now time.Time, stopPending bool) bool {
	if c.Status == "" || c.Status == "failed" || c.Status == "stopped" && !c.Restart {
		return false
	}
	running, intentional := p.manager.State(c.Identity)
	groupAlive := !running && p.manager.ProjectGroupAlive(c.Identity)
	elapsed := now.Sub(c.ChangedAt)
	switch c.Status {
	case "stop requested":
		if running {
			if c.Compose {
				target, err := p.composeStopTarget(context.Background(), &p.projects.data, copy.Directory, *c)
				if err != nil || c.ComposeStopRevision == "" || target.Revision != c.ComposeStopRevision {
					c.Status, c.Error, c.Restart = "stop failed", "Compose containers changed. Review the current list.", false
					return true
				}
			}
			var err error
			if c.GroupStopRevision != "" && !control.ReviewedStopForcesPID {
				err = p.manager.StopReviewed(c.Identity, false, c.GroupStopRevision)
			} else {
				err = p.manager.Stop(c.Identity, false, false)
			}
			if err != nil {
				c.Error = err.Error()
				c.Status, c.Restart = "stop failed", false
			} else {
				c.Status = "stopping"
			}
		} else if groupAlive || c.RetryAfterStop {
			c.Status = "stopping"
		} else {
			c.Status = "stopped"
		}
	case "stopping":
		if (running || groupAlive) && elapsed < 5*time.Second {
			return false
		}
		if running || groupAlive {
			c.Status, c.Error, c.Restart = "stop failed", "process did not exit after graceful stop", false
		} else if c.RetryAfterStop {
			c.RetryAfterStop = false
			p.componentFailed(c, "readiness check timed out")
		} else {
			c.Status = "stopped"
		}
	case "stop failed":
		if running || groupAlive {
			return false
		}
		c.Status = "stopped"
	case "stopped":
		if copy.StopError != "" {
			c.Status, c.Restart, c.Error = "failed", false, "restart cancelled because a process did not stop"
			return true
		}
		if stopPending {
			return false
		}
		for _, other := range copy.Components {
			if other.stopPending() {
				return false
			}
			if other.Status == "stop failed" {
				c.Status, c.Restart, c.Error = "failed", false, "restart cancelled because a process did not stop"
				return true
			}
		}
		c.ComponentRun = ComponentRun{Status: "queued"}
	case "starting", "ready":
		switch {
		case intentional && !running:
			if groupAlive {
				c.Status = "stopping"
			} else {
				c.Status = "stopped"
			}
		case groupAlive:
			c.Status, c.Error = "failed", "launch command exited while child processes were still running"
		case !running:
			p.componentFailed(c, "process exited unexpectedly")
		case c.Status == "starting" && elapsed >= 500*time.Millisecond && control.LoopbackReady(c.ReadyPort):
			c.Status, c.Error = "ready", ""
		case c.Status == "starting" && elapsed >= 20*time.Second:
			c.Status, c.Error = "failed", "readiness check timed out"
			if c.Attempts > 0 && c.AutoRecover {
				c.Status, c.RetryAfterStop = "stop requested", true
			}
		case c.Status == "ready" && c.Attempts > 0 && elapsed >= 10*time.Second:
			c.Attempts = 0
		default:
			return false
		}
	case "queued", "recovering", "blocked":
		if c.Status == "recovering" && elapsed < time.Second {
			return false
		}
		for _, dependency := range c.Dependencies {
			upstream := component(copy, dependency)
			if running, _ := p.manager.State(upstream.Identity); running && upstream.Status == "ready" {
				continue
			}
			if upstream.Status == "failed" || upstream.Status == "blocked" || upstream.Status == "stopped" || upstream.Status == "stop failed" {
				if c.Status == "recovering" || c.Status == "blocked" && c.Error == "waiting for "+dependency {
					return false
				}
				c.Status, c.Error = "blocked", "waiting for "+dependency
				return true
			}
			return false
		}
		if c.Status == "recovering" {
			c.Attempts++
		}
		if c.ReadyPort != 0 && control.LoopbackReady(c.ReadyPort) {
			p.componentFailed(c, "ready TCP port is already in use")
			break
		}
		parameters := c.Parameters
		if c.Compose {
			parameters = compose.Scoped(parameters, copy.Directory)
			inventory := p.docker.Inventory(context.Background())
			c.ComposeScope, c.ComposeExisting = inventory.Scope, nil
			for _, container := range inventory.Containers {
				if container.Group == compose.ProjectName(copy.Directory) {
					c.ComposeExisting = append(c.ComposeExisting, container.ID)
				}
			}
		}
		id, err := p.manager.LaunchProject(parameters)
		if err != nil {
			p.componentFailed(c, err.Error())
		} else {
			c.Identity, c.Status, c.Error = id, "starting", ""
		}
	default:
		return false
	}
	c.ChangedAt = now
	return true
}

func (p *Panel) componentFailed(c *Component, message string) {
	c.Status, c.Error = "failed", message
	if c.AutoRecover {
		if c.Attempts < 3 {
			c.Status = "recovering"
		} else {
			c.Error = fmt.Sprintf("automatic recovery failed after %d retries: %s", c.Attempts, message)
		}
	}
}
