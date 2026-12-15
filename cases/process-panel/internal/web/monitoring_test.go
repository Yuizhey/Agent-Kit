package web_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/settings"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/web"
)

type mutableProcesses struct {
	mu    sync.Mutex
	items []app.Process
}

type incrementingCPUProcesses struct{ count atomic.Uint64 }

func (source *incrementingCPUProcesses) List(context.Context) ([]app.Process, error) {
	return []app.Process{{PID: 909, StartedAt: 123, Name: "worker", CPUTimeSeconds: float64(source.count.Add(1))}}, nil
}

func (source *mutableProcesses) List(context.Context) ([]app.Process, error) {
	source.mu.Lock()
	defer source.mu.Unlock()
	return append([]app.Process(nil), source.items...), nil
}
func (source *mutableProcesses) set(items []app.Process) {
	source.mu.Lock()
	source.items = items
	source.mu.Unlock()
}

func TestOverviewAggregatesResourcesAndStreamsLiveSnapshots(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	otherRoot := t.TempDir()
	processes := &mutableProcesses{items: []app.Process{
		{PID: 101, Name: "node", StartedAt: time.Now().Add(-30 * time.Hour).UnixMilli(), WorkingDirectory: root, LikelyDevelopment: true, Ports: []uint32{3000}, MemoryBytes: 1024},
		{PID: 102, Name: "node", StartedAt: time.Now().Add(-28 * time.Hour).UnixMilli(), WorkingDirectory: root, LikelyDevelopment: true, Ports: []uint32{3001}, MemoryBytes: 2048},
		{PID: 103, Name: "worker", StartedAt: time.Now().Add(-time.Hour).UnixMilli(), LikelyDevelopment: true, MemoryBytes: 512},
		{PID: 104, Name: "node", StartedAt: time.Now().Add(-time.Hour).UnixMilli(), WorkingDirectory: otherRoot, LikelyDevelopment: true, Ports: []uint32{3002}, MemoryBytes: 256},
		{PID: 105, Name: "agent-child", ParentPID: 200, ParentStartedAt: 1000, StartedAt: 3000, Agent: "Codex", Session: "confirmed-session"},
		{PID: 200, Name: "unrelated-reused-pid", StartedAt: 2000},
	}}
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	panel := app.New(processes, db)
	server := httptest.NewServer(web.Handler(panel, fstest.MapFS{}))
	defer server.Close()
	monitorCtx, stopMonitor := context.WithCancel(t.Context())
	monitorDone := make(chan struct{})
	go func() { defer close(monitorDone); panel.Monitor(monitorCtx) }()
	defer func() { stopMonitor(); <-monitorDone }()
	response, err := server.Client().Post(server.URL+"/api/projects", "application/json", strings.NewReader(fmt.Sprintf(`{"directory":%q}`, root)))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("create project: %s", response.Status)
	}
	response, err = server.Client().Get(server.URL + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var overview app.Overview
	if err := json.NewDecoder(response.Body).Decode(&overview); err != nil {
		t.Fatal(err)
	}
	if overview.Processes != 6 || overview.ActiveProjects != 1 || overview.OccupiedPorts != 3 || len(overview.UnassignedProcesses) != 4 || overview.MemoryBytes != 3840 {
		t.Fatalf("unexpected Overview aggregation: %+v", overview)
	}
	if len(overview.Projects) != 1 || !overview.Projects[0].Active || overview.Projects[0].Processes != 2 {
		t.Fatalf("active project resources were not grouped: %+v", overview.Projects)
	}
	var duplicates, longRuntimes, sessionLeftovers int
	for _, item := range overview.Attention {
		if item.Kind == "duplicate-server" {
			duplicates++
			if !strings.Contains(item.Detail, "2 node processes") {
				t.Fatalf("unrelated servers were grouped as duplicates: %s", item.Detail)
			}
		}
		if item.Kind == "long-runtime" {
			longRuntimes++
		}
		if item.Kind == "session-leftover" {
			sessionLeftovers++
		}
	}
	if duplicates != 1 || longRuntimes != 2 || sessionLeftovers != 1 {
		t.Fatalf("expected duplicate and long-runtime alerts, got %+v", overview.Attention)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/overview/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.StatusCode != http.StatusOK || !strings.HasPrefix(stream.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("overview SSE response: %s %q", stream.Status, stream.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(stream.Body)
	readSnapshot := func() app.Overview {
		t.Helper()
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "data: ") {
				var snapshot app.Overview
				if err := json.Unmarshal([]byte(strings.TrimPrefix(scanner.Text(), "data: ")), &snapshot); err != nil {
					t.Fatal(err)
				}
				return snapshot
			}
		}
		t.Fatalf("Overview SSE stream ended: %v", scanner.Err())
		return app.Overview{}
	}
	if !scanner.Scan() || scanner.Text() != "event: overview" {
		t.Fatalf("missing Overview SSE event: %v", scanner.Err())
	}
	if snapshot := readSnapshot(); snapshot.Processes != 6 {
		t.Fatalf("initial Overview event had %d processes", snapshot.Processes)
	}
	processes.set(nil)
	if snapshot := readSnapshot(); snapshot.Processes != 0 {
		t.Fatalf("Overview SSE did not update after process exit: %d processes", snapshot.Processes)
	}
	waitForHistory := func(wantKind string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			response, err := server.Client().Get(server.URL + "/api/history")
			if err != nil {
				t.Fatal(err)
			}
			var events []app.HistoryEvent
			err = json.NewDecoder(response.Body).Decode(&events)
			response.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				if event.PID == 101 && event.Kind == wantKind {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("background monitor did not record %s event", wantKind)
	}
	waitForHistory("started")
	waitForHistory("exited")
}

func TestHistoryAndChartsRespectSevenDayAndOneHourWindows(t *testing.T) {
	database := filepath.Join(t.TempDir(), "settings.sqlite")
	db, err := settings.Open(database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Truncate(time.Millisecond)
	old := app.Process{PID: 11, StartedAt: now.Add(-8 * 24 * time.Hour).UnixMilli(), Name: "old", LaunchSource: "Terminal"}
	if err := db.RecordObservation(t.Context(), now.Add(-8*24*time.Hour), []app.Process{old}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordObservation(t.Context(), now.Add(-8*24*time.Hour+time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	recent := app.Process{PID: 12, StartedAt: now.Add(-6 * 24 * time.Hour).UnixMilli(), Name: "recent", LaunchSource: "Agent (Codex)"}
	if err := db.RecordObservation(t.Context(), now.Add(-6*24*time.Hour), []app.Process{recent}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordObservation(t.Context(), now.Add(-5*24*time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{now.Add(-61 * time.Minute), now.Add(-59 * time.Minute), now.Add(-time.Minute)} {
		if err := db.SaveResourceSample(t.Context(), app.ResourceSample{At: at, CPUPercent: 17, MemoryBytes: 2048, Processes: []app.ProcessMetric{}, Containers: []app.ContainerMetric{}}); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(web.Handler(app.New(&mutableProcesses{}, db), fstest.MapFS{}))
	defer server.Close()
	response, err := server.Client().Get(server.URL + "/api/history")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var events []app.HistoryEvent
	if err := json.NewDecoder(response.Body).Decode(&events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].PID != 12 || events[1].PID != 12 {
		t.Fatalf("history retention did not keep only recent start and exit: %+v", events)
	}
	response, err = server.Client().Get(server.URL + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var overview app.Overview
	if err := json.NewDecoder(response.Body).Decode(&overview); err != nil {
		t.Fatal(err)
	}
	if len(overview.Samples) != 2 || overview.Samples[0].At.Before(now.Add(-60*time.Minute)) {
		t.Fatalf("one-hour chart window includes old samples: %+v", overview.Samples)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = settings.Open(database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server2 := httptest.NewServer(web.Handler(app.New(&mutableProcesses{}, db), fstest.MapFS{}))
	defer server2.Close()
	response, err = server2.Client().Get(server2.URL + "/api/history")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	events = nil
	if err := json.NewDecoder(response.Body).Decode(&events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("history did not survive service restart: %+v", events)
	}
}

func TestProcessCPUUsageUsesSharedSamplingIntervals(t *testing.T) {
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.New(&incrementingCPUProcesses{}, db), fstest.MapFS{}))
	defer server.Close()
	readCPU := func() float64 {
		t.Helper()
		response, err := server.Client().Get(server.URL + "/api/processes")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var processes []app.Process
		if err := json.NewDecoder(response.Body).Decode(&processes); err != nil {
			t.Fatal(err)
		}
		if len(processes) != 1 {
			t.Fatalf("got %d processes", len(processes))
		}
		return processes[0].CPUPercent
	}
	first, second := readCPU(), readCPU()
	if first != 0 || second != first {
		t.Fatalf("near-concurrent reads changed CPU sample: %.2f then %.2f", first, second)
	}
	time.Sleep(2100 * time.Millisecond)
	if next := readCPU(); next <= 0 {
		t.Fatalf("CPU usage did not update after the shared interval: %.2f", next)
	}
}
