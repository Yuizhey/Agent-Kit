package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/host"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/settings"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/web"
	"github.com/shirou/gopsutil/v4/process"
)

func groupRequest(t *testing.T, handler http.Handler, method, path string, input, output any, status int) {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != status {
		t.Fatalf("%s %s: got %d, want %d\n%s", method, path, response.Code, status, response.Body)
	}
	if output != nil {
		if err := json.Unmarshal(response.Body.Bytes(), output); err != nil {
			t.Fatal(err)
		}
	}
}

func buildGroupFixture(t *testing.T) string {
	t.Helper()
	fixture := filepath.Join(t.TempDir(), "process-fixture")
	if runtime.GOOS == "windows" {
		fixture += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", fixture, "../../cmd/process-fixture").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	return fixture
}

func TestGroupStopIsolatesSessionsAndWorkingCopies(t *testing.T) {
	fixture := buildGroupFixture(t)
	root := t.TempDir()
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
	for _, args := range [][]string{
		{"init", first},
		{"-C", first, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "Fixture"},
		{"-C", first, "worktree", "add", "--detach", second},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	db, err := settings.Open(filepath.Join(root, "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manager := control.NewWithServiceLookup(db, func(int32) (bool, error) { return false, nil })
	handler := web.Handler(app.NewWithControl(host.Processes{}, db, manager), fstest.MapFS{})
	call := func(method, path string, input, output any, status int) {
		t.Helper()
		groupRequest(t, handler, method, path, input, output, status)
	}
	add := func(path string) string {
		var registry app.Projects
		call("POST", "/api/projects", map[string]string{"directory": path}, &registry, 200)
		for _, project := range registry.Projects {
			for _, copy := range project.Copies {
				if filepath.Base(copy.Directory) == filepath.Base(path) {
					return copy.Directory
				}
			}
		}
		t.Fatal("working copy was not registered")
		return ""
	}
	first, second = add(first), add(second)
	start := func(directory, session string) (control.Identity, <-chan error) {
		t.Helper()
		cmd := exec.Command(fixture, "worker")
		cmd.Dir = directory
		cmd.Env = append(os.Environ(), "CODEX_THREAD_ID="+session, "CLAUDE_CODE_SESSION_ID=")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait(); close(exited) }()
		t.Cleanup(func() { _ = cmd.Process.Kill(); <-exited })
		proc, err := process.NewProcess(int32(cmd.Process.Pid))
		if err != nil {
			t.Fatal(err)
		}
		started, err := proc.CreateTime()
		if err != nil {
			t.Fatal(err)
		}
		return control.Identity{PID: proc.Pid, StartedAt: started}, exited
	}
	managed, _ := start(first, "session-one")
	other, otherExited := start(second, "session-two")
	// This fixture shares the working copy and session but remains unmanaged.
	unmanaged, unmanagedExited := start(first, "session-one")
	unknown, _ := start(first, "")

	var processes []app.Process
	call("GET", "/api/processes", nil, &processes, 200)
	for id, want := range map[control.Identity]string{managed: "session-one", other: "session-two", unmanaged: "session-one", unknown: ""} {
		index := slices.IndexFunc(processes, func(proc app.Process) bool { return proc.PID == id.PID && proc.StartedAt == id.StartedAt })
		if index < 0 || processes[index].Session != want || want != "" && processes[index].Agent != "Codex" {
			t.Fatalf("PID %d missing expected session %q", id.PID, want)
		}
	}
	for id, directory := range map[control.Identity]string{managed: first, other: second} {
		call("POST", "/api/control/adopt", map[string]any{"identity": id}, nil, 200)
		call("PUT", "/api/projects/association", app.Association{Identity: id, Directory: directory}, nil, 200)
	}

	var copy app.GroupPreview
	call("GET", "/api/group-stop?kind=copy&value="+url.QueryEscape(first), nil, &copy, 200)
	if len(copy.Targets) != 1 || copy.Targets[0].Identity != managed {
		t.Fatalf("working copy preview: %+v", copy)
	}
	var preview app.GroupPreview
	call("GET", "/api/group-stop?kind=session&agent=Codex&value=session-one", nil, &preview, 200)
	if len(preview.Targets) != 1 || preview.Targets[0].Identity != managed {
		t.Fatalf("session preview: %+v", preview)
	}
	reviewed := preview.Targets[0].Key
	forged := fmt.Sprintf("process:%d:%d", unmanaged.PID, unmanaged.StartedAt)
	request := app.GroupStop{
		Scope:   app.StopScope{Kind: "session", Agent: "Codex", Value: "session-one"},
		Preview: preview, Selected: []string{reviewed, forged}, Confirmed: true,
	}
	call("POST", "/api/group-stop", request, nil, 400)
	if !strings.HasPrefix(reviewed, "process:") {
		t.Fatalf("unexpected process key: %s", reviewed)
	}
	if running, _ := manager.State(managed); !running {
		t.Fatal("invalid selection stopped the reviewed fixture")
	}
	request.Selected = []string{reviewed}
	call("POST", "/api/group-stop", request, nil, 200)
	waitForFixtureExit(t, managed.PID, managed.StartedAt)
	for _, exited := range []<-chan error{unmanagedExited, otherExited} {
		select {
		case <-exited:
			t.Fatal("group stop affected an unselected fixture")
		default:
		}
	}
}

func TestReviewedStopKeepsPinnedProjectGroupMember(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix process-group fixture")
	}
	fixture := buildGroupFixture(t)
	directory := t.TempDir()
	// A named agent fixture starts the worker without setting a session marker.
	agent := filepath.Join(directory, "codex")
	if body, err := os.ReadFile(fixture); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(agent, body, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	manager := control.NewWithServiceLookup(nil, func(int32) (bool, error) { return false, nil })
	parent, err := manager.LaunchProject(control.Parameters{Executable: agent, Directory: directory, Args: []string{"supervise-worker"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Stop(parent, true, false) })
	handler := web.Handler(app.NewWithControl(host.Processes{}, nil, manager), fstest.MapFS{})
	var parentOnly app.GroupPreview
	groupRequest(t, handler, "GET", "/api/group-stop?kind=all", nil, &parentOnly, 200)
	if len(parentOnly.Targets) != 1 {
		t.Fatalf("expected the managed parent: %+v", parentOnly)
	}
	var child control.Identity
	deadline := time.Now().Add(5 * time.Second)
	for child.PID == 0 && time.Now().Before(deadline) {
		var processes []app.Process
		groupRequest(t, handler, "GET", "/api/processes", nil, &processes, 200)
		for _, proc := range processes {
			if proc.ParentPID == parent.PID && proc.StartedAt > 0 {
				if proc.Agent != "Codex" || proc.Session != "" {
					t.Fatalf("expected a known agent with unknown session: %+v", proc)
				}
				child = control.Identity{PID: proc.PID, StartedAt: proc.StartedAt}
			}
		}
		if child.PID == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if child.PID == 0 {
		t.Fatal("project child is unavailable")
	}
	groupRequest(t, handler, "POST", "/api/control/adopt", map[string]any{"identity": child}, nil, 200)
	childKey := fmt.Sprintf("process:%d:%d", child.PID, child.StartedAt)
	groupRequest(t, handler, "PUT", "/api/group-stop/pin", map[string]any{"key": childKey, "pinned": true}, nil, 200)
	var preview app.GroupPreview
	groupRequest(t, handler, "GET", "/api/group-stop?kind=all", nil, &preview, 200)
	if len(preview.Targets) != 2 {
		t.Fatalf("expected parent and separately managed child: %+v", preview)
	}
	leaderIndex := slices.IndexFunc(preview.Targets, func(target app.GroupTarget) bool { return target.Identity == parent })
	childIndex := slices.IndexFunc(preview.Targets, func(target app.GroupTarget) bool { return target.Identity == child })
	if leaderIndex < 0 || childIndex < 0 || preview.Targets[leaderIndex].Unavailable == "" || !preview.Targets[childIndex].Pinned {
		t.Fatalf("expected the pin to prevent a group signal: %+v", preview)
	}
	groupRequest(t, handler, "POST", "/api/group-stop", app.GroupStop{
		Scope: app.StopScope{Kind: "all"}, Preview: preview,
		Selected: []string{preview.Targets[leaderIndex].Key}, Confirmed: true,
	}, nil, 400)
	if running, _ := manager.State(child); !running {
		t.Fatal("the pinned group member did not survive")
	}

	for _, action := range []string{"stop", "force", "restart", "force-restart"} {
		groupRequest(t, handler, "POST", "/api/control/"+action, map[string]any{
			"identity": parent, "confirmed": true,
		}, nil, 409)
	}
	for _, identity := range []control.Identity{parent, child} {
		if running, _ := manager.State(identity); !running {
			t.Fatalf("unreviewed action stopped PID %d", identity.PID)
		}
	}
}
