package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/compose"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/docker"
)

type ContainerSettings struct {
	Managed     bool     `json:"managed"`
	Directories []string `json:"directories"`
}

type ContainerUpdate struct {
	Scope string `json:"scope"`
	ID    string `json:"id"`
	ContainerSettings
}

func containerKey(scope, id string) string { return "container:" + scope + ":" + id }

func processKey(id control.Identity) string {
	return fmt.Sprintf("process:%d:%d", id.PID, id.StartedAt)
}

func (p *Panel) SaveContainer(ctx context.Context, update ContainerUpdate) error {
	inventory := p.docker.Inventory(ctx)
	if inventory.Scope == "" || update.Scope != inventory.Scope ||
		!slices.ContainsFunc(inventory.Containers, func(c docker.Container) bool { return c.ID == update.ID }) {
		return errors.New("container is no longer available")
	}
	return p.changeProjects(func(s *Projects) error {
		if err := s.validateDirectories(update.Directories); err != nil {
			return err
		}
		if s.Containers == nil {
			s.Containers = make(map[string]map[string]ContainerSettings)
		}
		if s.Containers[update.Scope] == nil {
			s.Containers[update.Scope] = make(map[string]ContainerSettings)
		}
		s.Containers[update.Scope][update.ID] = update.ContainerSettings
		return nil
	})
}

type StopScope struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Agent string `json:"agent,omitempty"`
}

type GroupTarget struct {
	Key           string           `json:"key"`
	Name          string           `json:"name"`
	Identity      control.Identity `json:"identity,omitzero"`
	Container     string           `json:"container,omitempty"`
	Compose       string           `json:"compose,omitempty"`
	Shared        bool             `json:"shared"`
	Force         bool             `json:"force,omitempty"`
	Unavailable   string           `json:"unavailable,omitempty"`
	GroupRevision string           `json:"groupRevision,omitempty"`
	Members       string           `json:"members,omitempty"`
	OtherCopy     bool             `json:"otherCopy,omitempty"`
	Pinned        bool             `json:"pinned"`
}

type GroupPreview struct {
	Targets     []GroupTarget `json:"targets"`
	DockerScope string        `json:"dockerScope,omitempty"`
	DockerError string        `json:"dockerError,omitempty"`
}

type GroupStop struct {
	Scope     StopScope    `json:"scope"`
	Preview   GroupPreview `json:"preview"`
	Selected  []string     `json:"selected"`
	Confirmed bool         `json:"confirmed"`
}

func (p *Panel) GroupPreview(ctx context.Context, scope StopScope) (GroupPreview, error) {
	processes, err := p.processes.List(ctx)
	if err != nil {
		return GroupPreview{}, err
	}
	inventory := p.stopInventory(ctx, scope)
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	return p.groupPreviewLocked(scope, processes, inventory)
}

func (p *Panel) stopInventory(ctx context.Context, scope StopScope) docker.Snapshot {
	if scope.Kind == "agent" || scope.Kind == "session" {
		return docker.Snapshot{}
	}
	return p.docker.Inventory(ctx)
}

func (p *Panel) managedEntries() map[control.Identity]control.Entry {
	entries := make(map[control.Identity]control.Entry)
	for _, entry := range p.manager.Entries() {
		if entry.Running {
			entries[entry.Identity] = entry
		}
	}
	return entries
}

func (p *Panel) groupPreviewLocked(scope StopScope, processes []Process, inventory docker.Snapshot) (GroupPreview, error) {
	s := &p.projects.data
	if p.projectLoadError != nil {
		return GroupPreview{}, p.projectLoadError
	}
	switch scope.Kind {
	case "all":
	case "project":
		if !slices.ContainsFunc(s.Projects, func(project Project) bool { return project.ID == scope.Value }) {
			return GroupPreview{}, errors.New("project is not saved")
		}
	case "copy":
		if s.copy(scope.Value) == nil {
			return GroupPreview{}, errors.New("working copy is not saved")
		}
	case "agent", "session":
		if scope.Value == "" || scope.Kind == "session" && scope.Agent == "" {
			return GroupPreview{}, errors.New("select an agent or confirmed session")
		}
	default:
		return GroupPreview{}, errors.New("unknown stop scope")
	}

	preview := GroupPreview{Targets: []GroupTarget{}, DockerScope: inventory.Scope, DockerError: inventory.DockerError}
	s.applyAssociations(processes)
	entries := p.managedEntries()
	composeRunners := make(map[control.Identity]bool)
	composeComponents := make(map[string]composeComponent)
	for _, project := range s.Projects {
		for _, copy := range project.Copies {
			for _, c := range copy.Components {
				if c.Compose && c.Identity.PID > 0 {
					composeRunners[c.Identity] = true
					if c.ComposeScope != "" && entries[c.Identity].PanelLaunched {
						composeComponents[compose.ProjectName(copy.Directory)] = composeComponent{copy.Directory, c}
					}
				}
			}
		}
	}
	groups := processGroups(processes, entries)
	for _, proc := range processes {
		id := processID(proc)
		entry, managed := entries[id]
		if !managed || composeRunners[id] || !p.manager.GroupStopAllowed(id) {
			continue
		}
		switch scope.Kind {
		case "agent":
			if entry.PanelLaunched || proc.Agent != scope.Value {
				continue
			}
		case "session":
			if entry.PanelLaunched || proc.Agent != scope.Agent || proc.Session != scope.Value {
				continue
			}
		default:
			if !scope.matches(proc.Memberships) {
				continue
			}
		}
		key := processKey(id)
		group := groups[id]
		preview.Targets = append(preview.Targets, GroupTarget{Key: key, Name: fmt.Sprintf("%s · PID %d", proc.Name, proc.PID),
			Identity: id, Force: control.ReviewedStopForcesPID || !entry.GracefulAvailable, Shared: shared(proc.Memberships),
			OtherCopy: scope.otherCopy(proc.Memberships), Unavailable: group.unavailable, Members: strings.Join(group.names, ", "),
			GroupRevision: control.GroupRevision(group.pids),
			Pinned:        scope.Kind == "all" && s.Pins[key]})
	}
	for _, container := range inventory.Containers {
		key := containerKey(inventory.Scope, container.ID)
		config := s.Containers[inventory.Scope][container.ID]
		directories := config.Directories
		if owner, ok := composeComponents[container.Group]; ok && owner.manages(inventory, container) {
			config.Managed = true
			directories = append(slices.Clone(directories), owner.directory)
		}
		memberships := s.memberships(directories, true)
		if config.Managed && slices.Contains(container.Actions, "stop") && scope.matches(memberships) {
			preview.Targets = append(preview.Targets, GroupTarget{Key: key, Name: container.Name, Container: container.ID, Compose: container.Group,
				Shared: shared(memberships), OtherCopy: scope.otherCopy(memberships), Pinned: scope.Kind == "all" && s.Pins[key]})
		}
	}
	slices.SortFunc(preview.Targets, func(a, b GroupTarget) int { return strings.Compare(a.Key, b.Key) })
	return preview, nil
}

func (s StopScope) matches(memberships []Membership) bool {
	if s.Kind == "all" {
		return true
	}
	return slices.ContainsFunc(memberships, func(m Membership) bool {
		return m.Confirmed && (s.Kind == "copy" && m.Directory == s.Value || s.Kind == "project" && m.ProjectID == s.Value)
	})
}

func (s StopScope) otherCopy(memberships []Membership) bool {
	return s.Kind == "copy" && slices.ContainsFunc(memberships, func(m Membership) bool {
		return m.Directory != s.Value
	})
}

type groupMembers struct {
	names       []string
	pids        []int32
	unavailable string
}

func processGroups(processes []Process, entries map[control.Identity]control.Entry) map[control.Identity]groupMembers {
	leaders := map[int32]control.Identity{}
	groups := map[control.Identity]groupMembers{}
	if control.ReviewedStopForcesPID {
		return groups
	}
	for id, entry := range entries {
		if entry.ProjectGroup {
			leaders[id.PID] = id
		}
	}
	if len(leaders) == 0 {
		return groups
	}
	for _, proc := range processes {
		leader, found := leaders[control.ProcessGroup(proc.PID)]
		if !found || leader.PID == proc.PID {
			continue
		}
		group := groups[leader]
		group.pids = append(group.pids, proc.PID)
		group.names = append(group.names, fmt.Sprintf("%s (PID %d)", proc.Name, proc.PID))
		if _, managed := entries[processID(proc)]; managed {
			group.unavailable = "Stop independently managed group members first"
		}
		groups[leader] = group
	}
	return groups
}

type composeComponent struct {
	directory string
	component Component
}

func (owner composeComponent) manages(inventory docker.Snapshot, container docker.Container) bool {
	return owner.component.ComposeScope != "" && owner.component.ComposeScope == inventory.Scope &&
		!slices.Contains(owner.component.ComposeExisting, container.ID) &&
		slices.ContainsFunc(inventory.Groups, func(group docker.Group) bool {
			return group.Name == container.Group && group.Directory == owner.component.Parameters.Directory &&
				group.Error == "" && group.HasContainer(container.ID)
		})
}

func shared(memberships []Membership) bool {
	return len(memberships) > 1 && slices.ContainsFunc(memberships[1:], func(m Membership) bool {
		return m.ProjectID != memberships[0].ProjectID
	})
}

func (p *Panel) StopGroup(ctx context.Context, request GroupStop) error {
	if !request.Confirmed || len(request.Selected) == 0 {
		return errors.New("select and confirm the reviewed items")
	}
	p.groupStopMu.Lock()
	defer p.groupStopMu.Unlock()
	processes, err := p.processes.List(ctx)
	if err != nil {
		return err
	}
	inventory := p.stopInventory(ctx, request.Scope)
	p.projects.mu.Lock()
	current, err := p.groupPreviewLocked(request.Scope, processes, inventory)
	p.projects.mu.Unlock()
	if err != nil {
		return err
	}
	if current.DockerScope != request.Preview.DockerScope || current.DockerError != request.Preview.DockerError ||
		!slices.Equal(current.Targets, request.Preview.Targets) {
		return errors.New("stop preview changed. Review the current list")
	}
	targets := make(map[string]GroupTarget, len(current.Targets))
	for _, target := range current.Targets {
		targets[target.Key] = target
	}
	for _, key := range request.Selected {
		target, ok := targets[key]
		if !ok || target.Pinned || target.Unavailable != "" {
			return errors.New("selection contains an unavailable or pinned item")
		}
		delete(targets, key)
	}
	var stopErrors error
	for _, target := range current.Targets {
		if _, excluded := targets[target.Key]; excluded {
			continue
		}
		if target.Container != "" {
			err = p.docker.StopManagedContainer(ctx, current.DockerScope, target.Container)
		} else {
			err = p.manager.StopReviewed(target.Identity, target.Force, target.GroupRevision)
		}
		if err != nil {
			stopErrors = errors.Join(stopErrors, fmt.Errorf("stop %s: %w", target.Name, err))
		}
	}
	return stopErrors
}

func (p *Panel) Pin(ctx context.Context, key string, pinned bool) error {
	if pinned {
		preview, err := p.GroupPreview(ctx, StopScope{Kind: "all"})
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(preview.Targets, func(t GroupTarget) bool { return t.Key == key }) {
			return errors.New("only available managed items can be pinned")
		}
	}
	return p.changeProjects(func(s *Projects) error {
		if s.Pins == nil {
			s.Pins = make(map[string]bool)
		}
		if pinned {
			s.Pins[key] = true
		} else {
			delete(s.Pins, key)
		}
		return nil
	})
}
