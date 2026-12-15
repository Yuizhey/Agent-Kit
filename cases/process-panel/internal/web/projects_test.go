package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/host"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/settings"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/web"
	"github.com/shirou/gopsutil/v4/process"
)

func TestProjectFolderPersistsAfterServiceRestart(t *testing.T) {
	database := filepath.Join(t.TempDir(), "settings.sqlite")
	folder := t.TempDir()
	request := func(method string, payload []byte) *httptest.ResponseRecorder {
		db, err := settings.Open(database)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		req := httptest.NewRequest(method, "http://127.0.0.1/api/projects", strings.NewReader(string(payload)))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}).ServeHTTP(response, req)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", method, response.Code, response.Body)
		}
		return response
	}
	payload, _ := json.Marshal(map[string]string{"directory": folder})
	request("POST", payload)
	response := request("GET", nil)
	var snapshot app.Projects
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Projects) != 1 || len(snapshot.Projects[0].Copies) != 1 || snapshot.Projects[0].Copies[0].Directory != expected {
		t.Fatalf("folder missing: %s", response.Body)
	}
}

func TestWorkingCopyRunsThroughHTTPAndEvents(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "process-fixture")
	if runtime.GOOS == "windows" {
		fixture += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", fixture, "../../cmd/process-fixture").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	parent := t.TempDir()
	primary := filepath.Join(parent, "primary")
	second := filepath.Join(parent, "second")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", primary)
	git("-C", primary, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "Fixture")
	git("-C", primary, "worktree", "add", "--detach", second)
	primary, _ = filepath.EvalSymlinks(primary)
	second, _ = filepath.EvalSymlinks(second)
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// The test runner may use a system service. Keep the fixture under test-owned control.
	manager := control.NewWithServiceLookup(db, func(int32) (bool, error) { return false, nil })
	panel := app.NewWithControl(host.Processes{}, db, manager)
	ctx, cancel := context.WithCancel(context.Background())
	monitorDone := make(chan struct{})
	go func() { defer close(monitorDone); panel.MonitorProjects(ctx) }()
	defer func() {
		cancel()
		<-monitorDone
		for _, entry := range manager.Entries() {
			if entry.Running {
				_ = manager.Stop(entry.Identity, true, false)
			}
		}
	}()
	server := httptest.NewServer(web.Handler(panel, fstest.MapFS{}))
	defer server.Close()
	call := func(method, path string, input, output any, status int) {
		t.Helper()
		body, _ := json.Marshal(input)
		req, err := http.NewRequest(method, server.URL+"/api/projects"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != status {
			data, _ := io.ReadAll(response.Body)
			t.Fatalf("%s %s: %d %s", method, path, response.StatusCode, data)
		}
		if output != nil {
			if err := json.NewDecoder(response.Body).Decode(output); err != nil {
				t.Fatal(err)
			}
		}
	}
	var snapshot app.Projects
	call("POST", "/watch", map[string]string{"directory": parent}, &snapshot, 200)
	if len(snapshot.Projects) != 1 || len(snapshot.Projects[0].Copies) != 2 {
		t.Fatalf("expected one project with two working copies: %+v", snapshot)
	}

	later := filepath.Join(parent, "later")
	if err := os.Mkdir(later, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(later, "go.mod"), nil, 0600); err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	marker := filepath.Join(primary, "retry-marker")
	fixtureComponent := func(name string, args ...string) app.Component {
		return app.Component{Name: name, Parameters: control.Parameters{Executable: fixture, Args: args}}
	}
	serve := fixtureComponent("listener", "delayed-listener", address)
	serve.ReadyPort = port
	dependent := fixtureComponent("dependent", "wait-for-listener", address)
	dependent.Dependencies = []string{"listener"}
	failing := fixtureComponent("failing", "require-file", marker)
	failing.AutoRecover = true
	independent := fixtureComponent("worker", "worker")
	independent.AutoRecover = true
	if runtime.GOOS != "windows" {
		independent.Parameters.Executable = "/bin/sh"
		independent.Parameters.Args = []string{"-c", `"$1" worker & echo "child=$!"; wait`, "fixture-wrapper", fixture}
	}
	save := func(dir string, components ...app.Component) {
		t.Helper()
		call("PUT", "/components", map[string]any{"directory": dir, "components": components}, nil, 200)
	}
	save(primary, serve, dependent, failing, independent)
	save(second, independent)
	call("POST", "/actions/start", app.ProjectAction{Directory: primary}, nil, 200)
	call("POST", "/actions/start", app.ProjectAction{Directory: second}, nil, 200)

	eventCtx, stopEvents := context.WithTimeout(context.Background(), 25*time.Second)
	defer stopEvents()
	req, err := http.NewRequestWithContext(eventCtx, "GET", server.URL+"/api/projects/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventStream, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer eventStream.Body.Close()
	events := bufio.NewScanner(eventStream.Body)
	events.Buffer(make([]byte, 4096), 2<<20)
	at := func(s app.Projects, dir, name string) app.Component {
		for _, project := range s.Projects {
			for _, copy := range project.Copies {
				if copy.Directory == dir {
					for _, c := range copy.Components {
						if c.Name == name {
							return c
						}
					}
				}
			}
		}
		return app.Component{}
	}
	wait := func(matches func(app.Projects) bool) app.Projects {
		t.Helper()
		for events.Scan() {
			data, ok := strings.CutPrefix(events.Text(), "data: ")
			if !ok {
				continue
			}
			var state app.Projects
			if err := json.Unmarshal([]byte(data), &state); err != nil {
				t.Fatal(err)
			}
			if matches(state) {
				return state
			}
		}
		t.Fatalf("expected project event, last data %s: %v", events.Text(), events.Err())
		return app.Projects{}
	}

	wait(func(s app.Projects) bool {
		return at(s, primary, "worker").Status == "ready" && at(s, primary, "dependent").Identity.PID == 0
	})
	failed := wait(func(s app.Projects) bool {
		return at(s, primary, "failing").Status == "failed" && at(s, primary, "dependent").Status == "ready" &&
			at(s, second, "worker").Status == "ready" && len(s.Projects) == 2
	})
	bad := at(failed, primary, "failing")
	if bad.Attempts != 3 || !strings.Contains(bad.Error, "3 retries") || !strings.Contains(bad.Output, "required fixture file") {
		t.Fatalf("unexpected failure: %+v", bad)
	}
	discovered := exec.Command(fixture, "worker")
	discovered.Dir = primary
	if err := discovered.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = discovered.Process.Kill(); _ = discovered.Wait() }()
	proc, err := process.NewProcess(int32(discovered.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	startedAt, err := proc.CreateTime()
	if err != nil {
		t.Fatal(err)
	}
	discoveredID := control.Identity{PID: proc.Pid, StartedAt: startedAt}
	call("POST", "", map[string]any{"identity": discoveredID}, &snapshot, 200)
	var confirmed bool
	for _, association := range snapshot.Associations {
		if association.Identity == discoveredID && association.Directory == primary {
			confirmed = true
		}
	}
	if !confirmed {
		t.Fatalf("process association was not confirmed: %+v", snapshot.Associations)
	}
	call("PUT", "/association", app.Association{Identity: discoveredID, Directory: second}, &snapshot, 200)
	if len(snapshot.Associations) != 1 || snapshot.Associations[0].Directory != second {
		t.Fatalf("correction was not saved: %+v", snapshot.Associations)
	}
	var childID control.Identity
	if runtime.GOOS != "windows" {
		var pid int32
		if _, err := fmt.Sscanf(at(failed, primary, "worker").Output, "child=%d", &pid); err != nil {
			t.Fatal(err)
		}
		child, err := process.NewProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		startedAt, err := child.CreateTime()
		if err != nil {
			t.Fatal(err)
		}
		childID = control.Identity{PID: pid, StartedAt: startedAt}
		defer func() {
			if samePID, err := process.NewProcess(pid); err == nil {
				if current, err := samePID.CreateTime(); err == nil && current == startedAt {
					_ = samePID.Kill()
				}
			}
		}()
	}
	healthy := at(failed, primary, "worker").Identity
	other := at(failed, second, "worker").Identity
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	call("POST", "/actions/retry", app.ProjectAction{Directory: primary, Component: "failing"}, nil, 200)
	recovered := wait(func(s app.Projects) bool { return at(s, primary, "failing").Status == "ready" })
	if at(recovered, primary, "worker").Identity != healthy {
		t.Fatal("targeted retry replaced a healthy component")
	}
	call("POST", "/actions/stop", app.ProjectAction{Directory: primary}, nil, 400)
	var preview []app.StopTarget
	call("GET", "/stop-preview?directory="+url.QueryEscape(primary), nil, &preview, 200)
	if len(preview) != 4 {
		t.Fatalf("unexpected stop preview: %+v", preview)
	}
	call("POST", "/actions/stop", app.ProjectAction{Directory: primary, Preview: preview}, nil, 200)
	stopped := wait(func(s app.Projects) bool {
		return at(s, primary, "worker").Status == "stopped" && at(s, primary, "failing").Status == "stopped"
	})
	if childID.PID > 0 {
		waitForFixtureExit(t, childID.PID, childID.StartedAt)
	}
	if worker := at(stopped, second, "worker"); worker.Identity != other || worker.Status != "ready" {
		t.Fatalf("stop affected the other working copy: %+v", worker)
	}
	call("GET", "/stop-preview?directory="+url.QueryEscape(second), nil, &preview, 200)
	if len(preview) != 1 || preview[0].Identity != other {
		t.Fatalf("other worker is no longer running: %+v", preview)
	}
	call("POST", "/actions/restart", app.ProjectAction{Directory: second, Preview: preview}, nil, 200)
	restarted := wait(func(s app.Projects) bool {
		worker := at(s, second, "worker")
		return worker.Identity != other && worker.Status == "ready"
	})
	if worker := at(restarted, primary, "worker"); worker.Identity != healthy || worker.Status != "stopped" || worker.Attempts != 0 {
		t.Fatalf("deliberately stopped component recovered: %+v", worker)
	}

}
