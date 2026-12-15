package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
)

type NotificationPreferences struct {
	ServerExit          bool `json:"serverExit"`
	ProjectStartFailure bool `json:"projectStartFailure"`
	HighMemory          bool `json:"highMemory"`
	SessionLeftover     bool `json:"sessionLeftover"`
}

type Notification struct {
	Kind    string
	Title   string
	Message string
}

type notificationStore interface {
	NotificationPreferences(context.Context) (NotificationPreferences, error)
	SaveNotificationPreferences(context.Context, NotificationPreferences) error
}

type Startup interface {
	Enabled() (bool, error)
	SetEnabled(bool) error
}

type background struct {
	startup Startup
	deliver func(context.Context, Notification) error
	queue   chan Notification
	memory  map[memoryTarget]bool
}

// ConfigureBackground installs platform adapters before serving requests or starting monitors.
func (p *Panel) ConfigureBackground(startup Startup, deliver func(context.Context, Notification) error) {
	p.background = background{startup: startup, deliver: deliver}
	if deliver != nil {
		p.background.queue = make(chan Notification, 64)
	}
}

func (p *Panel) StartupEnabled() (bool, error) {
	if p.background.startup == nil {
		return false, errors.New("startup registration is unavailable")
	}
	return p.background.startup.Enabled()
}

func (p *Panel) SetStartup(enabled bool) error {
	if p.background.startup == nil {
		return errors.New("startup registration is unavailable")
	}
	return p.background.startup.SetEnabled(enabled)
}

func (p *Panel) NotificationPreferences(ctx context.Context) (NotificationPreferences, error) {
	store, ok := p.settings.(notificationStore)
	if !ok {
		return NotificationPreferences{}, errors.New("notification preferences are unavailable")
	}
	return store.NotificationPreferences(ctx)
}

func (p *Panel) SaveNotificationPreferences(ctx context.Context, preferences NotificationPreferences) error {
	store, ok := p.settings.(notificationStore)
	if !ok {
		return errors.New("notification preferences are unavailable")
	}
	return store.SaveNotificationPreferences(ctx, preferences)
}

func (p NotificationPreferences) allows(kind string) bool {
	switch kind {
	case "server-exit":
		return p.ServerExit
	case "project-start-failure":
		return p.ProjectStartFailure
	case "high-memory":
		return p.HighMemory
	case "session-leftover":
		return p.SessionLeftover
	default:
		return false
	}
}

func (p *Panel) notify(event Notification) {
	if p.background.queue == nil {
		return
	}
	select {
	case p.background.queue <- event:
	default:
		log.Printf("notification queue full: %s", event.Kind)
	}
}

func (p *Panel) deliverNotifications(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-p.background.queue:
			preferences, err := p.NotificationPreferences(ctx)
			if err != nil {
				log.Printf("read notification preferences: %v", err)
				continue
			}
			if !preferences.allows(event.Kind) {
				continue
			}
			timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
			err = p.background.deliver(timeout, event)
			cancel()
			if err != nil {
				log.Printf("deliver %s notification: %v", event.Kind, err)
			}
		}
	}
}

type memoryTarget struct {
	process   ProcessID
	container string
}

func (p *Panel) notifyMemory(snapshot Overview) {
	active := make(map[memoryTarget]bool)
	for _, process := range snapshot.ProcessesList {
		if process.LikelyDevelopment && process.MemoryBytes >= highMemoryBytes {
			key := memoryTarget{process: ProcessID{PID: process.PID, StartedAt: process.StartedAt}}
			active[key] = true
			if !p.background.memory[key] {
				message := fmt.Sprintf("%s (PID %d) uses at least 1 GiB of memory.", process.Name, process.PID)
				p.notify(Notification{"high-memory", "High process memory", message})
			}
		}
	}
	for _, container := range snapshot.ContainerList {
		if container.State != "running" {
			continue
		}
		key := memoryTarget{container: container.ID}
		if container.Usage == nil {
			active[key] = p.background.memory[key]
			continue
		}
		if container.Usage.MemoryBytes >= highMemoryBytes {
			active[key] = true
			if !p.background.memory[key] {
				message := fmt.Sprintf("%s uses at least 1 GiB of memory.", container.Name)
				p.notify(Notification{"high-memory", "High container memory", message})
			}
		}
	}
	if snapshot.DockerError != "" {
		// Absence of a reading cannot clear a container's previous threshold state.
		for key, wasHigh := range p.background.memory {
			if key.container != "" {
				active[key] = wasHigh
			}
		}
	}
	p.background.memory = active
}

func indexProcesses(processes []Process) map[ProcessID]Process {
	index := make(map[ProcessID]Process, len(processes))
	for _, process := range processes {
		index[ProcessID{PID: process.PID, StartedAt: process.StartedAt}] = process
	}
	return index
}

func (p *Panel) notifySnapshot(before, after Overview) {
	if p.background.queue == nil {
		return
	}
	p.notifyMemory(after)
	previous := indexProcesses(before.ProcessesList)
	current := indexProcesses(after.ProcessesList)
	for id, process := range previous {
		child, stillRunning := current[id]
		owner := process.AgentProcess
		_, ownerObserved := previous[owner]
		_, ownerAlive := current[owner]
		if stillRunning && ownerObserved && !ownerAlive && process.Session != "" &&
			process.Agent == child.Agent && process.Session == child.Session {
			message := fmt.Sprintf("%s (PID %d) remains after its %s agent exited.", process.Name, process.PID, process.Agent)
			p.notify(Notification{"session-leftover", "Agent session process remains", message})
		}
		if !stillRunning && process.LikelyDevelopment && len(process.Ports) > 0 && !p.deliberateExit(id, previous) {
			message := fmt.Sprintf("%s (PID %d) exited.", process.Name, process.PID)
			p.notify(Notification{"server-exit", "Server exited", message})
		}
	}
}

func (p *Panel) deliberateExit(id ProcessID, previous map[ProcessID]Process) bool {
	for depth := 0; depth < 64; depth++ {
		process, observed := previous[id]
		if !observed {
			break
		}
		if _, intentional := p.manager.State(control.Identity(id)); intentional {
			return true
		}
		if process.ParentStartedAt == 0 || process.ParentStartedAt > process.StartedAt || process.ParentPID == process.PID {
			break
		}
		id = ProcessID{PID: process.ParentPID, StartedAt: process.ParentStartedAt}
	}
	return false
}
