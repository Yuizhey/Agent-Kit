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

type notificationKey struct {
	kind      string
	process   ProcessID
	container string
}

func snapshotNotifications(snapshot Overview) map[notificationKey]Notification {
	events := make(map[notificationKey]Notification)
	for _, item := range snapshot.Attention {
		switch item.Kind {
		case "high-container-memory":
			events[notificationKey{kind: "high-memory", container: item.ContainerID}] = Notification{"high-memory", item.Title, item.Detail}
		case "session-leftover":
			id := ProcessID{PID: item.PID, StartedAt: item.StartedAt}
			events[notificationKey{kind: item.Kind, process: id}] = Notification{item.Kind, item.Title, item.Detail}
		}
	}
	for _, process := range snapshot.ProcessesList {
		if process.LikelyDevelopment && process.MemoryBytes >= highMemoryBytes {
			id := ProcessID{PID: process.PID, StartedAt: process.StartedAt}
			message := fmt.Sprintf("%s (PID %d) uses at least 1 GiB of memory.", process.Name, process.PID)
			events[notificationKey{kind: "high-memory", process: id}] = Notification{"high-memory", "High process memory", message}
		}
	}
	return events
}

func (p *Panel) notifySnapshot(before, after Overview) {
	if p.background.queue == nil {
		return
	}
	previous := snapshotNotifications(before)
	pending := snapshotNotifications(after)
	current := make(map[ProcessID]Process, len(after.ProcessesList))
	for _, process := range after.ProcessesList {
		current[ProcessID{PID: process.PID, StartedAt: process.StartedAt}] = process
	}
	for _, process := range before.ProcessesList {
		id := ProcessID{PID: process.PID, StartedAt: process.StartedAt}
		child, stillRunning := current[id]
		parent := ProcessID{PID: process.ParentPID, StartedAt: process.ParentStartedAt}
		_, parentAlive := current[parent]
		// Unix reparents surviving children to the system when their previous parent exits.
		if stillRunning && child.ParentPID <= 1 && parent.PID > 1 && parent.StartedAt > 0 && !parentAlive &&
			process.Agent != "" && process.Session != "" && process.Agent == child.Agent && process.Session == child.Session {
			key := notificationKey{kind: "session-leftover", process: id}
			message := fmt.Sprintf("%s (PID %d) remains after its %s session parent exited.", process.Name, process.PID, process.Agent)
			pending[key] = Notification{"session-leftover", "Agent session process remains", message}
		}
	}
	for key, event := range pending {
		if _, active := previous[key]; !active {
			p.notify(event)
		}
	}

	for _, process := range before.ProcessesList {
		id := ProcessID{PID: process.PID, StartedAt: process.StartedAt}
		if _, stillRunning := current[id]; !process.LikelyDevelopment || len(process.Ports) == 0 || stillRunning {
			continue
		}
		if _, intentional := p.manager.State(control.Identity(id)); !intentional {
			message := fmt.Sprintf("%s (PID %d) exited.", process.Name, process.PID)
			p.notify(Notification{"server-exit", "Server exited", message})
		}
	}
}
