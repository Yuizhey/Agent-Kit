package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/compose"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/workspace"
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
	Identity    control.Identity `json:"identity"`
	Directory   string           `json:"directory"`
	Directories []string         `json:"directories,omitempty"`
}
type Projects struct {
	Containers   map[string]map[string]ContainerSettings `json:"containers,omitempty"`
	Pins         map[string]bool                         `json:"pins,omitempty"`
	Projects     []Project                               `json:"projects"`
	Watches      []string                                `json:"watches"`
	Associations []Association                           `json:"associations"`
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
func suggestions(path string) []Suggestion {
	if parameters, ok := compose.Suggest(path); ok {
		return []Suggestion{{Command: "docker compose up", Compose: true, Parameters: &parameters}}
	}
	return nil
}

func (s *Projects) addCopy(ctx context.Context, path string) *WorkingCopy {
	common := workspace.GitCommonDirectory(ctx, path)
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
	p.groupStopMu.Lock()
	defer p.groupStopMu.Unlock()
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
	path, err := workspace.Directory(path)
	if err != nil {
		return err
	}
	if identity != (control.Identity{}) {
		if root := workspace.GitPath(ctx, path, "--show-toplevel"); root != "" {
			path = root
		}
	}
	return p.changeProjects(func(s *Projects) error {
		copy := s.addCopy(ctx, path)
		if found.PID > 0 {
			var directories []string
			index := slices.IndexFunc(s.Associations, func(a Association) bool { return a.Identity == identity })
			if index >= 0 {
				directories = slices.Clone(s.Associations[index].directories())
			}
			if !slices.Contains(directories, path) {
				directories = append(directories, path)
			}
			if len(directories) == 1 {
				s.associate(Association{Identity: identity, Directory: path})
			} else {
				s.associate(Association{Identity: identity, Directories: directories})
			}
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
	p.groupStopMu.Lock()
	defer p.groupStopMu.Unlock()
	if value.Identity.PID <= 0 || value.Identity.StartedAt <= 0 {
		return control.ErrIdentity
	}
	return p.changeProjects(func(s *Projects) error {
		if err := s.validateDirectories(value.directories()); err != nil {
			return err
		}
		s.associate(value)
		return nil
	})
}
func (p *Panel) WatchProjects(ctx context.Context, path string) error {
	path, err := workspace.Directory(path)
	if err != nil {
		return err
	}
	return p.changeProjects(func(s *Projects) error {
		if !slices.Contains(s.Watches, path) {
			s.Watches = append(s.Watches, path)
		}
		return s.discover(ctx, path)
	})
}
func (s *Projects) discover(ctx context.Context, parent string) error {
	return workspace.Discover(ctx, parent, func(path string) {
		if s.copy(path) == nil {
			s.addCopy(ctx, path)
		}
	})
}

func (p *Panel) applyProjects(snapshot []Process) {
	p.projects.mu.Lock()
	defer p.projects.mu.Unlock()
	p.projects.data.applyAssociations(snapshot)
}

type Membership struct {
	ProjectID string `json:"projectId"`
	Project   string `json:"project"`
	Directory string `json:"directory"`
	Confirmed bool   `json:"confirmed"`
}

func (a Association) directories() []string {
	if len(a.Directories) > 0 {
		return a.Directories
	}
	if a.Directory != "" {
		return []string{a.Directory}
	}
	return nil
}

func (s *Projects) validateDirectories(directories []string) error {
	for _, directory := range directories {
		if s.copy(directory) == nil {
			return errors.New("working copy is not saved")
		}
	}
	return nil
}

func (s *Projects) memberships(directories []string, confirmed bool) []Membership {
	var memberships []Membership
	for _, project := range s.Projects {
		for _, copy := range project.Copies {
			if slices.Contains(directories, copy.Directory) {
				memberships = append(memberships, Membership{project.ID, project.Name, copy.Directory, confirmed})
			}
		}
	}
	return memberships
}

func (s *Projects) applyAssociations(snapshot []Process) {
	for i := range snapshot {
		proc := &snapshot[i]
		id := processID(*proc)
		var directories []string
		index := slices.IndexFunc(s.Associations, func(a Association) bool { return a.Identity == id })
		if index >= 0 {
			directories = slices.Clone(s.Associations[index].directories())
			proc.ProjectAssociation = "confirmed"
		}
		var best string
		for _, project := range s.Projects {
			for _, copy := range project.Copies {
				if id.PID > 0 && slices.ContainsFunc(copy.Components, func(c Component) bool { return c.Identity == id }) {
					directories = append(directories, copy.Directory)
					proc.ProjectAssociation = "confirmed"
				}
				if len(copy.Directory) > len(best) && workspace.Contains(proc.WorkingDirectory, copy.Directory) {
					best = copy.Directory
				}
			}
		}
		if proc.ProjectAssociation != "confirmed" && best != "" {
			directories = []string{best}
		}
		proc.Memberships = s.memberships(directories, proc.ProjectAssociation == "confirmed")
		if len(proc.Memberships) > 0 {
			proc.Project, proc.WorkingCopy = proc.Memberships[0].Project, proc.Memberships[0].Directory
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
