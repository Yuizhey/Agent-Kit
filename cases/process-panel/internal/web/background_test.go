package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/settings"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/web"
)

func TestBackgroundPreferencesAndNotificationsWithoutBrowser(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	processes := &mutableProcesses{}
	serverProcess := app.Process{PID: 900, StartedAt: 1000, Name: "fixture-server", LikelyDevelopment: true, Ports: []uint32{3000}}
	parent := app.Process{PID: 902, StartedAt: 900, Name: "agent"}
	leftover := app.Process{PID: 903, StartedAt: 1100, ParentPID: parent.PID, ParentStartedAt: parent.StartedAt,
		Name: "agent-worker", Agent: "Codex", Session: "confirmed-session",
		AgentProcess: app.ProcessID{PID: parent.PID, StartedAt: parent.StartedAt}}
	processes.set([]app.Process{serverProcess, parent, leftover})
	db, err := settings.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	panel := app.New(processes, db)
	server := httptest.NewServer(web.Handler(panel, fstest.MapFS{}))
	req, err := http.NewRequest(http.MethodPut, server.URL+"/api/settings/notifications",
		bytes.NewBufferString(`{"serverExit":true,"projectStartFailure":false,"highMemory":false,"sessionLeftover":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	server.Close()
	db.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save preferences: HTTP %d", resp.StatusCode)
	}

	db, err = settings.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	panel = app.New(processes, db)
	delivered := make(chan app.Notification, 4)
	panel.ConfigureBackground(nil, func(ctx context.Context, event app.Notification) error {
		select {
		case delivered <- event:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	server = httptest.NewServer(web.Handler(panel, fstest.MapFS{}))
	defer server.Close()
	resp, err = server.Client().Get(server.URL + "/api/settings/notifications")
	if err != nil {
		t.Fatal(err)
	}
	var saved app.NotificationPreferences
	err = json.NewDecoder(resp.Body).Decode(&saved)
	resp.Body.Close()
	if err != nil || saved != (app.NotificationPreferences{ServerExit: true, SessionLeftover: true}) {
		t.Fatalf("read saved preferences: %+v, %v", saved, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		panel.Monitor(ctx)
	}()
	defer func() { cancel(); <-monitorDone }()

	deadline := time.Now().Add(20 * time.Second)
	for {
		history, err := panel.History(ctx)
		if len(history) == 3 && err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("service did not observe fixture: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	leftover.ParentPID, leftover.ParentStartedAt, leftover.AgentProcess = 1, 0, app.ProcessID{}
	leftover.Agent, leftover.Session = "", ""
	processes.set([]app.Process{leftover, {PID: 901, StartedAt: 2000, Name: "worker", LikelyDevelopment: true, MemoryBytes: 2 << 30}})
	expected := map[string]string{
		"server-exit":      "fixture-server (PID 900) exited.",
		"session-leftover": "agent-worker (PID 903) remains after its Codex agent exited.",
	}
	timeout := time.After(20 * time.Second)
	for len(expected) > 0 {
		select {
		case event := <-delivered:
			if expected[event.Kind] != event.Message {
				t.Fatalf("unexpected notification: %+v", event)
			}
			delete(expected, event.Kind)
		case <-timeout:
			t.Fatalf("events did not reach the notification adapter: %v", expected)
		}
	}
	checkOverview := func(wantLeftover bool) {
		t.Helper()
		response, err := server.Client().Get(server.URL + "/api/overview")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var overview app.Overview
		if err := json.NewDecoder(response.Body).Decode(&overview); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, alert := range overview.Attention {
			if alert.Kind == "session-leftover" && alert.PID == leftover.PID && alert.StartedAt == leftover.StartedAt {
				found = true
			}
		}
		if found != wantLeftover {
			t.Fatalf("leftover alert present = %t, want %t", found, wantLeftover)
		}
	}
	checkOverview(true)
	select {
	case event := <-delivered:
		t.Fatalf("disabled or repeated notification: %+v", event)
	case <-time.After(3500 * time.Millisecond):
	}
	checkOverview(true)
	leftover.StartedAt++
	processes.set([]app.Process{leftover})
	checkOverview(false)
}

func TestBackgroundDeliversMemoryAndProjectStartFailure(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := settings.Open(filepath.Join(root, "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	processes := &mutableProcesses{items: []app.Process{
		{PID: 900, StartedAt: 1000, Name: "memory-worker", LikelyDevelopment: true, MemoryBytes: 1 << 30},
	}}
	panel := app.New(processes, db)
	delivered := make(chan app.Notification, 4)
	panel.ConfigureBackground(nil, func(ctx context.Context, event app.Notification) error {
		select {
		case delivered <- event:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	server := httptest.NewServer(web.Handler(panel, fstest.MapFS{}))
	defer server.Close()
	command := func(method, path string, input any) {
		t.Helper()
		payload, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(method, server.URL+path, bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("%s %s: %s (%s)", method, path, resp.Status, body)
		}
	}
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := uint16(occupied.Addr().(*net.TCPAddr).Port)
	command(http.MethodPut, "/api/settings/notifications", app.NotificationPreferences{HighMemory: true, ProjectStartFailure: true})
	command(http.MethodPost, "/api/projects", map[string]string{"directory": root})
	command(http.MethodPut, "/api/projects/components", map[string]any{
		"directory": root,
		"components": []app.Component{
			{Name: "listener", ReadyPort: port, Parameters: control.Parameters{Executable: "fixture"}},
		},
	})
	command(http.MethodPost, "/api/projects/actions/start", app.ProjectAction{Directory: root})

	ctx, cancel := context.WithCancel(t.Context())
	monitorDone := make(chan struct{})
	projectsDone := make(chan struct{})
	go func() { defer close(monitorDone); panel.Monitor(ctx) }()
	go func() { defer close(projectsDone); panel.MonitorProjects(ctx) }()
	defer func() { cancel(); <-monitorDone; <-projectsDone }()

	expected := map[string]string{
		"high-memory":           "High process memory",
		"project-start-failure": "Project start failed",
	}
	timeout := time.After(20 * time.Second)
	for len(expected) > 0 {
		select {
		case event := <-delivered:
			if expected[event.Kind] != event.Title {
				t.Fatalf("unexpected notification: %+v", event)
			}
			delete(expected, event.Kind)
		case <-timeout:
			t.Fatalf("events did not reach the notification adapter: %v", expected)
		}
	}
}
