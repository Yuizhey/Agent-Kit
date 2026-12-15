package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/docker"
)

type Process struct {
	Agent              string       `json:"agent,omitempty"`
	Session            string       `json:"session,omitempty"`
	Memberships        []Membership `json:"memberships,omitempty"`
	WorkingCopy        string       `json:"workingCopy,omitempty"`
	ProjectAssociation string       `json:"projectAssociation,omitempty"`
	PID                int32        `json:"pid"`
	Name               string       `json:"name"`
	ParentPID          int32        `json:"parentPid"`
	StartedAt          int64        `json:"startedAt"`
	WorkingDirectory   string       `json:"workingDirectory"`
	Command            string       `json:"command"`
	LaunchSource       string       `json:"launchSource"`
	LikelyDevelopment  bool         `json:"likelyDevelopment"`
	Project            string       `json:"project,omitempty"`
	Ports              []uint32     `json:"ports"`
	CPUPercent         float64      `json:"cpuPercent"`
	MemoryBytes        uint64       `json:"memoryBytes"`
	CPUTimeSeconds     float64      `json:"-"`
}

type Theme string

const (
	Light Theme = "light"
	Dark  Theme = "dark"
)

var ErrInvalidTheme = errors.New("theme must be light or dark")

type ProcessSource interface {
	List(context.Context) ([]Process, error)
}

type ThemeStore interface {
	Theme(context.Context) (Theme, error)
	SaveTheme(context.Context, Theme) error
}

type Panel struct {
	processes        ProcessSource
	settings         ThemeStore
	manager          *control.Manager
	projects         projectRegistry
	projectLoadError error
	docker           docker.Service
	groupStopMu      sync.Mutex
	monitoring       monitoringStore
	monitorMu        sync.RWMutex
	monitorSnapshot  Overview
	cpuSamples       map[ProcessID]cpuSample
}

func New(processes ProcessSource, settings ThemeStore) *Panel {
	store, _ := settings.(control.Store)
	return NewWithControl(processes, settings, control.New(store))
}

func NewWithControl(processes ProcessSource, settings ThemeStore, manager *control.Manager) *Panel {
	p := &Panel{processes: processes, settings: settings, manager: manager}
	p.monitoring, _ = settings.(monitoringStore)
	p.initProjects(settings)
	return p
}

func (p *Panel) Processes(ctx context.Context) ([]Process, error) {
	snapshot, err := p.processes.List(ctx)
	if err != nil {
		return nil, err
	}
	p.monitorMu.Lock()
	if p.cpuSamples == nil {
		p.cpuSamples = map[ProcessID]cpuSample{}
	}
	now := time.Now()
	current := make(map[ProcessID]cpuSample, len(snapshot))
	for i := range snapshot {
		id := ProcessID{PID: snapshot[i].PID, StartedAt: snapshot[i].StartedAt}
		sample := cpuSample{total: snapshot[i].CPUTimeSeconds, at: now}
		if old, ok := p.cpuSamples[id]; ok && now.After(old.at) && sample.total >= old.total {
			snapshot[i].CPUPercent = (sample.total - old.total) / now.Sub(old.at).Seconds() * 100
		}
		current[id] = sample
	}
	p.cpuSamples = current
	p.monitorMu.Unlock()
	entries := p.manager.Entries()
	for i := range snapshot {
		for _, entry := range entries {
			if snapshot[i].PID == entry.Identity.PID && snapshot[i].StartedAt == entry.Identity.StartedAt && entry.Running && entry.PanelLaunched {
				snapshot[i].LaunchSource = "Panel"
				snapshot[i].Agent, snapshot[i].Session = "", ""
			}
		}
	}
	p.applyProjects(snapshot)
	return snapshot, nil
}

func (p *Panel) Theme(ctx context.Context) (Theme, error) {
	return p.settings.Theme(ctx)
}

func (p *Panel) SaveTheme(ctx context.Context, theme Theme) error {
	if theme != Light && theme != Dark {
		return ErrInvalidTheme
	}
	return p.settings.SaveTheme(ctx, theme)
}

func (p *Panel) Control() *control.Manager { return p.manager }

func (p *Panel) Docker() *docker.Service { return &p.docker }
