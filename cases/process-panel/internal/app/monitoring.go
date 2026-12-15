package app

import (
	"context"
	"fmt"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/compose"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/docker"
)

type ProcessID struct {
	PID       int32
	StartedAt int64
}
type cpuSample struct {
	total float64
}

const (
	monitorInterval = 3 * time.Second
	highMemoryBytes = 1 << 30
)

type monitoringStore interface {
	RecordObservation(context.Context, time.Time, []Process) error
	SaveResourceSample(context.Context, ResourceSample) error
	History(context.Context, time.Time, time.Time) ([]HistoryEvent, error)
	ResourceHistory(context.Context, time.Time) ([]ResourceSample, error)
}

type systemResourceSource interface {
	Resources(context.Context) (float64, uint64, error)
}

type HistoryEvent struct {
	PID          int32     `json:"pid"`
	StartedAt    int64     `json:"startedAt"`
	Name         string    `json:"name"`
	Project      string    `json:"project,omitempty"`
	LaunchSource string    `json:"launchSource"`
	Kind         string    `json:"kind"`
	At           time.Time `json:"at"`
}

type ResourceSample struct {
	At          time.Time         `json:"at"`
	CPUPercent  float64           `json:"cpuPercent"`
	MemoryBytes uint64            `json:"memoryBytes"`
	Processes   []ProcessMetric   `json:"processes"`
	Containers  []ContainerMetric `json:"containers"`
}

type ProcessMetric struct {
	PID         int32   `json:"pid"`
	StartedAt   int64   `json:"startedAt"`
	Name        string  `json:"name"`
	Project     string  `json:"project,omitempty"`
	CPUPercent  float64 `json:"cpuPercent"`
	MemoryBytes uint64  `json:"memoryBytes"`
}

type ContainerMetric struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Project     string  `json:"project,omitempty"`
	CPUPercent  float64 `json:"cpuPercent"`
	MemoryBytes uint64  `json:"memoryBytes"`
}

type ProjectResource struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Active      bool    `json:"active"`
	Processes   int     `json:"processes"`
	CPUPercent  float64 `json:"cpuPercent"`
	MemoryBytes uint64  `json:"memoryBytes"`
}

type Attention struct {
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Suggestion  string `json:"suggestion"`
	PID         int32  `json:"pid,omitempty"`
	StartedAt   int64  `json:"startedAt,omitempty"`
	ContainerID string `json:"containerId,omitempty"`
}

type Overview struct {
	At                   time.Time          `json:"at"`
	CPUPercent           float64            `json:"cpuPercent"`
	MemoryBytes          uint64             `json:"memoryBytes"`
	ActiveProjects       int                `json:"activeProjects"`
	Processes            int                `json:"processes"`
	Containers           int                `json:"containers"`
	OccupiedPorts        int                `json:"occupiedPorts"`
	Projects             []ProjectResource  `json:"projects"`
	UnassignedProcesses  []Process          `json:"unassignedProcesses"`
	UnassignedContainers []docker.Container `json:"unassignedContainers"`
	ProcessesList        []Process          `json:"processesList"`
	ContainerList        []docker.Container `json:"containerList"`
	DockerError          string             `json:"dockerError,omitempty"`
	Attention            []Attention        `json:"attention"`
	History              []HistoryEvent     `json:"history"`
	Samples              []ResourceSample   `json:"samples"`
	sessionLeftovers     []Attention
}

// Monitor records process starts, exits, and resource samples while the browser is closed.
func (p *Panel) Monitor(ctx context.Context) {
	if p.monitoring == nil {
		return
	}
	if p.background.deliver != nil {
		delivery, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.deliverNotifications(delivery)
		}()
		defer func() { cancel(); <-done }()
	}
	initial := time.Now()
	if err := p.capture(ctx, initial); err == nil {
		if err := p.monitoring.SaveResourceSample(ctx, makeResourceSample(initial, p.currentOverview(ctx, initial))); err != nil {
			log.Printf("save resource sample: %v", err)
		}
	} else {
		log.Printf("record monitoring snapshot: %v", err)
	}
	ticker := time.NewTicker(monitorInterval)
	defer ticker.Stop()
	lastResourceSample := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := p.capture(ctx, now); err != nil {
				log.Printf("record monitoring snapshot: %v", err)
				continue
			}
			if lastResourceSample.IsZero() || now.Sub(lastResourceSample) >= time.Minute {
				overview := p.currentOverview(ctx, now)
				sample := makeResourceSample(now, overview)
				if err := p.monitoring.SaveResourceSample(ctx, sample); err != nil {
					log.Printf("save resource sample: %v", err)
				}
				lastResourceSample = now
			}
		}
	}
}

func (p *Panel) capture(ctx context.Context, now time.Time) error {
	processes, err := p.Processes(ctx)
	if err != nil {
		return err
	}
	if err := p.monitoring.RecordObservation(ctx, now, processes); err != nil {
		return err
	}
	snapshot, err := p.liveSnapshot(ctx, now, processes)
	if err != nil {
		return err
	}
	p.monitorMu.Lock()
	previous := p.monitorSnapshot
	snapshot.sessionLeftovers = trackSessionLeftovers(previous, snapshot)
	snapshot.addSessionLeftovers(snapshot.sessionLeftovers)
	p.monitorSnapshot = snapshot
	p.monitorMu.Unlock()
	p.notifySnapshot(previous, snapshot)
	return nil
}

func (p *Panel) currentOverview(ctx context.Context, now time.Time) Overview {
	p.monitorMu.RLock()
	overview := p.monitorSnapshot
	p.monitorMu.RUnlock()
	if !overview.At.IsZero() {
		overview.At = now
	}
	return overview
}

func (p *Panel) Overview(ctx context.Context) (Overview, error) {
	overview, err := p.LiveOverview(ctx)
	if err != nil {
		return Overview{}, err
	}
	now := overview.At
	if p.monitoring != nil {
		overview.History, err = p.monitoring.History(ctx, now.Add(-7*24*time.Hour), now)
		if err != nil {
			return Overview{}, err
		}
		overview.Samples, err = p.monitoring.ResourceHistory(ctx, now.Add(-time.Hour))
		if err != nil {
			return Overview{}, err
		}
	}
	return overview, nil
}

func (p *Panel) LiveOverview(ctx context.Context) (Overview, error) {
	processes, err := p.Processes(ctx)
	if err != nil {
		return Overview{}, err
	}
	overview, err := p.liveSnapshot(ctx, time.Now(), processes)
	if err != nil {
		return Overview{}, err
	}
	p.monitorMu.RLock()
	leftovers := p.monitorSnapshot.sessionLeftovers
	p.monitorMu.RUnlock()
	overview.addSessionLeftovers(leftovers)
	return overview, nil
}

func (p *Panel) liveSnapshot(ctx context.Context, now time.Time, processes []Process) (Overview, error) {
	projects, err := p.Projects()
	if err != nil {
		return Overview{}, err
	}
	dockerSnapshot := p.docker.Snapshot(ctx)
	return p.withSystemResources(ctx, buildOverview(now, processes, projects, dockerSnapshot, nil, nil)), nil
}

func (p *Panel) withSystemResources(ctx context.Context, overview Overview) Overview {
	if source, ok := p.processes.(systemResourceSource); ok {
		if cpu, memory, err := source.Resources(ctx); err == nil {
			overview.CPUPercent, overview.MemoryBytes = cpu, memory
		}
	}
	return overview
}

func (p *Panel) History(ctx context.Context) ([]HistoryEvent, error) {
	if p.monitoring == nil {
		return []HistoryEvent{}, nil
	}
	now := time.Now()
	return p.monitoring.History(ctx, now.Add(-7*24*time.Hour), now)
}

func buildOverview(now time.Time, processes []Process, projects Projects, containers docker.Snapshot, history []HistoryEvent, samples []ResourceSample) Overview {
	result := Overview{At: now, Processes: len(processes), Containers: runningContainers(containers), Projects: []ProjectResource{}, UnassignedProcesses: []Process{}, UnassignedContainers: []docker.Container{}, ProcessesList: processes, ContainerList: containers.Containers, DockerError: containers.DockerError, Attention: []Attention{}, History: history, Samples: samples}
	ports := map[uint32]bool{}
	projectIndex := map[string]int{}
	projectByDirectory := map[string]string{}
	composeProjectIDs := map[string]string{}
	for _, project := range projects.Projects {
		projectIndex[project.ID] = len(result.Projects)
		result.Projects = append(result.Projects, ProjectResource{ID: project.ID, Name: project.Name})
		for _, copy := range project.Copies {
			projectByDirectory[copy.Directory] = project.ID
			composeProjectIDs[compose.ProjectName(copy.Directory)] = project.ID
		}
	}
	active := map[string]bool{}
	for _, proc := range processes {
		result.CPUPercent += proc.CPUPercent
		result.MemoryBytes += proc.MemoryBytes
		for _, port := range proc.Ports {
			ports[port] = true
		}
		if len(proc.Memberships) == 0 {
			result.UnassignedProcesses = append(result.UnassignedProcesses, proc)
		} else {
			for _, member := range proc.Memberships {
				index, ok := projectIndex[member.ProjectID]
				if !ok {
					index = len(result.Projects)
					projectIndex[member.ProjectID] = index
					result.Projects = append(result.Projects, ProjectResource{ID: member.ProjectID, Name: member.Project})
				}
				result.Projects[index].Processes++
				result.Projects[index].CPUPercent += proc.CPUPercent
				result.Projects[index].MemoryBytes += proc.MemoryBytes
				active[member.ProjectID] = true
				result.Projects[index].Active = true
			}
		}
	}
	for _, container := range containers.Containers {
		if container.State != "running" {
			continue
		}
		for _, mapping := range container.Ports {
			published, _, found := strings.Cut(mapping, " → ")
			if !found {
				continue
			}
			_, port, err := net.SplitHostPort(published)
			if err != nil {
				continue
			}
			value, err := strconv.ParseUint(port, 10, 16)
			if err == nil && value != 0 {
				ports[uint32(value)] = true
			}
		}
		if container.Usage != nil {
			result.MemoryBytes += container.Usage.MemoryBytes
			if container.Usage.CPUPercent != nil {
				result.CPUPercent += *container.Usage.CPUPercent
			}
		}
		projectID := composeProjectIDs[container.Group]
		if directories := projects.Containers[containers.Scope][container.ID].Directories; len(directories) > 0 {
			for _, directory := range directories {
				if id := projectByDirectory[directory]; id != "" {
					projectID = id
					break
				}
			}
		}
		if projectID != "" {
			active[projectID] = true
			result.Projects[projectIndex[projectID]].Active = true
		}
		if projectID != "" && container.Usage != nil {
			index := projectIndex[projectID]
			result.Projects[index].MemoryBytes += container.Usage.MemoryBytes
			if container.Usage.CPUPercent != nil {
				result.Projects[index].CPUPercent += *container.Usage.CPUPercent
			}
		}
		if projectID == "" {
			result.UnassignedContainers = append(result.UnassignedContainers, container)
		}
	}
	result.OccupiedPorts = len(ports)
	for _, project := range result.Projects {
		if active[project.ID] {
			result.ActiveProjects++
		}
	}
	result.Attention = attention(now, processes, containers.Containers)
	slices.SortFunc(result.Projects, func(a, b ProjectResource) int { return strings.Compare(a.Name, b.Name) })
	return result
}

func runningContainers(snapshot docker.Snapshot) int {
	count := 0
	for _, container := range snapshot.Containers {
		if container.State == "running" {
			count++
		}
	}
	return count
}

func attention(now time.Time, processes []Process, containers []docker.Container) []Attention {
	results := []Attention{}
	type serverKey struct{ name, directory string }
	byServer := map[serverKey][]Process{}
	byIdentity := map[ProcessID]bool{}
	for _, process := range processes {
		byIdentity[ProcessID{PID: process.PID, StartedAt: process.StartedAt}] = true
		if process.LikelyDevelopment && len(process.Ports) > 0 {
			directory := process.WorkingCopy
			if directory == "" {
				directory = process.WorkingDirectory
			}
			if directory != "" {
				key := serverKey{name: strings.ToLower(process.Name), directory: directory}
				byServer[key] = append(byServer[key], process)
			}
		}
	}
	for _, process := range processes {
		age := time.Duration(now.UnixMilli()-process.StartedAt) * time.Millisecond
		if process.LikelyDevelopment && process.StartedAt > 0 && age >= 24*time.Hour {
			results = append(results, Attention{Kind: "long-runtime", Title: "Long-running process", Detail: process.Name + " has run for at least 24 hours.", Suggestion: "Inspect its project and decide whether it should keep running.", PID: process.PID, StartedAt: process.StartedAt})
		}
		parent := ProcessID{PID: process.ParentPID, StartedAt: process.ParentStartedAt}
		if process.Agent != "" && process.Session != "" && process.ParentPID > 1 && !byIdentity[parent] {
			results = append(results, Attention{Kind: "session-leftover", Title: "Agent session process remains", Detail: process.Name + " still carries a confirmed " + process.Agent + " session ID after its parent exited.", Suggestion: "Inspect the process before stopping it.", PID: process.PID, StartedAt: process.StartedAt})
		}
		directory := process.WorkingCopy
		if directory == "" {
			directory = process.WorkingDirectory
		}
		group := byServer[serverKey{name: strings.ToLower(process.Name), directory: directory}]
		if len(group) > 1 && group[0].PID == process.PID {
			results = append(results, Attention{Kind: "duplicate-server", Title: "Duplicate server instances", Detail: fmt.Sprintf("%d %s processes are listening on ports.", len(group), process.Name), Suggestion: "Compare their projects and ports before stopping an instance.", PID: process.PID, StartedAt: process.StartedAt})
		}
	}
	for _, container := range containers {
		if container.State == "running" && container.Usage != nil && container.Usage.MemoryBytes >= highMemoryBytes {
			results = append(results, Attention{Kind: "high-container-memory", Title: "High container memory", Detail: fmt.Sprintf("%s uses at least 1 GiB of memory.", container.Name), Suggestion: "Inspect the container and its workload before taking action.", ContainerID: container.ID})
		}
	}
	return results
}

func makeResourceSample(now time.Time, overview Overview) ResourceSample {
	sample := ResourceSample{At: now, CPUPercent: overview.CPUPercent, MemoryBytes: overview.MemoryBytes, Processes: []ProcessMetric{}, Containers: []ContainerMetric{}}
	for _, proc := range overview.ProcessesList {
		sample.Processes = append(sample.Processes, ProcessMetric{PID: proc.PID, StartedAt: proc.StartedAt, Name: proc.Name, Project: proc.Project, CPUPercent: proc.CPUPercent, MemoryBytes: proc.MemoryBytes})
	}
	for _, container := range overview.ContainerList {
		if container.State != "running" || container.Usage == nil {
			continue
		}
		metric := ContainerMetric{ID: container.ID, Name: container.Name, CPUPercent: 0, MemoryBytes: container.Usage.MemoryBytes}
		if container.Usage.CPUPercent != nil {
			metric.CPUPercent = *container.Usage.CPUPercent
		}
		sample.Containers = append(sample.Containers, metric)
	}
	return sample
}

func sameLeftover(a, b Attention) bool {
	return a.Kind == b.Kind && a.PID == b.PID && a.StartedAt == b.StartedAt
}

func trackSessionLeftovers(before, after Overview) []Attention {
	previous := indexProcesses(before.ProcessesList)
	current := indexProcesses(after.ProcessesList)
	leftovers := make([]Attention, 0, len(before.sessionLeftovers))
	for _, alert := range before.sessionLeftovers {
		if _, running := current[ProcessID{PID: alert.PID, StartedAt: alert.StartedAt}]; running {
			leftovers = append(leftovers, alert)
		}
	}
	for id, child := range current {
		process := previous[id]
		owner := process.AgentProcess
		_, ownerObserved := previous[owner]
		_, ownerAlive := current[owner]
		// After reparenting, the host may no longer be able to read the child's session.
		conflictingAgent := child.Agent != "" && child.Agent != process.Agent
		conflictingSession := child.Session != "" && child.Session != process.Session
		if !ownerObserved || ownerAlive || process.Session == "" || conflictingAgent || conflictingSession {
			continue
		}
		alert := Attention{
			Kind: "session-leftover", Title: "Agent session process remains",
			Detail:     fmt.Sprintf("%s (PID %d) remains after its %s agent exited.", process.Name, process.PID, process.Agent),
			Suggestion: "Inspect the process before stopping it.", PID: id.PID, StartedAt: id.StartedAt,
		}
		if !slices.ContainsFunc(leftovers, func(previous Attention) bool { return sameLeftover(previous, alert) }) {
			leftovers = append(leftovers, alert)
		}
	}
	return leftovers
}

func (overview *Overview) addSessionLeftovers(leftovers []Attention) {
	current := indexProcesses(overview.ProcessesList)
	for _, alert := range leftovers {
		if _, running := current[ProcessID{PID: alert.PID, StartedAt: alert.StartedAt}]; !running {
			continue
		}
		if !slices.ContainsFunc(overview.Attention, func(existing Attention) bool { return sameLeftover(existing, alert) }) {
			overview.Attention = append(overview.Attention, alert)
		}
	}
}
