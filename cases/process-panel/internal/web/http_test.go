package web_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestProcessesListANewLocalProcess(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "process-fixture")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", binary, "../../cmd/process-fixture").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}

	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
	defer server.Close()

	fixture := exec.Command(binary)
	stdin, err := fixture.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		if err := fixture.Wait(); err != nil {
			t.Errorf("wait for fixture: %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/processes", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("process %d did not appear: %v", fixture.Process.Pid, err)
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			t.Fatalf("process snapshot returned %s", res.Status)
		}
		var snapshot []struct {
			PID  int
			Name string
		}
		err = json.NewDecoder(res.Body).Decode(&snapshot)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, process := range snapshot {
			if process.PID == fixture.Process.Pid && strings.EqualFold(process.Name, filepath.Base(binary)) {
				return
			}
		}

		select {
		case <-ctx.Done():
			t.Fatalf("process %d (%s) did not appear", fixture.Process.Pid, filepath.Base(binary))
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func TestThemeSurvivesServiceRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	withService := func(check func(*httptest.Server)) {
		t.Helper()
		db, err := settings.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		server := httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
		defer server.Close()
		check(server)
	}
	withService(func(server *httptest.Server) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut,
			server.URL+"/api/settings/theme", strings.NewReader(`{"theme":"dark"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("save theme returned %s", res.Status)
		}
	})
	withService(func(server *httptest.Server) {
		res, err := server.Client().Get(server.URL + "/api/settings/theme")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("read theme returned %s", res.Status)
		}
		var setting struct{ Theme string }
		if err := json.NewDecoder(res.Body).Decode(&setting); err != nil {
			t.Fatal(err)
		}
		if setting.Theme != "dark" {
			t.Fatalf("theme after restart = %q, want dark", setting.Theme)
		}
	})
}

func TestProcessEventsProvideSnapshot(t *testing.T) {
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/processes/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("event stream: status %s, content type %q", res.Status, res.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			var snapshot []app.Process
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &snapshot); err != nil {
				t.Fatal(err)
			}
			if len(snapshot) == 0 {
				t.Fatal("empty snapshot")
			}
			return
		}
	}
	t.Fatalf("event stream ended before snapshot: %v", scanner.Err())
}

func TestFindListenerInProcessSnapshot(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
	defer server.Close()
	res, err := server.Client().Get(server.URL + "/api/processes")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var snapshot []app.Process
	if err := json.NewDecoder(res.Body).Decode(&snapshot); err != nil {
		t.Fatal(err)
	}
	port := uint32(listener.Addr().(*net.TCPAddr).Port)
	for _, process := range snapshot {
		if int(process.PID) == os.Getpid() {
			for _, found := range process.Ports {
				if found == port {
					return
				}
			}
			t.Fatalf("process %d: port %d missing from %v", process.PID, port, process.Ports)
		}
	}
	t.Fatalf("process %d missing", os.Getpid())
}

func TestManagedProcessRestartAndOutput(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "process-fixture")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", binary, "../../cmd/process-fixture").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
	defer server.Close()
	type identity struct {
		PID       int   `json:"pid"`
		StartedAt int64 `json:"startedAt"`
	}
	type response struct {
		Identity identity `json:"identity"`
	}
	action := func(name string, body any) (int, response) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		res, err := server.Client().Post(server.URL+"/api/control/"+name, "application/json", strings.NewReader(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var result response
		if res.StatusCode == http.StatusOK {
			if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
		} else {
			body, _ := io.ReadAll(res.Body)
			t.Logf("%s: %s", name, strings.TrimSpace(string(body)))
		}
		return res.StatusCode, result
	}
	params := map[string]any{"executable": binary, "args": []string{"worker"}, "directory": filepath.Dir(binary)}
	status, first := action("launch", map[string]any{"parameters": params})
	if status != http.StatusOK || first.Identity.PID == 0 {
		t.Fatalf("launch status %d", status)
	}
	owned := []identity{first.Identity}
	defer func() {
		for _, id := range owned {
			if p, err := process.NewProcess(int32(id.PID)); err == nil {
				if started, err := p.CreateTime(); err == nil && started == id.StartedAt {
					_ = p.Kill()
				}
			}
			waitForFixtureExit(t, int32(id.PID), id.StartedAt)
		}
	}()
	status, second := action("launch", map[string]any{"parameters": params})
	if status != http.StatusOK {
		t.Fatalf("second launch %d", status)
	}
	owned = append(owned, second.Identity)
	deadline := time.Now().Add(5 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		res, err := server.Client().Get(fmt.Sprintf("%s/api/logs?pid=%d&startedAt=%d", server.URL, first.Identity.PID, first.Identity.StartedAt))
		if err != nil {
			t.Fatal(err)
		}
		var logs struct {
			Output    string
			Available bool
		}
		err = json.NewDecoder(res.Body).Decode(&logs)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if logs.Available && strings.Contains(logs.Output, "fixture started") {
			found = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !found {
		t.Fatal("startup output missing")
	}
	if runtime.GOOS != "windows" {
		notExecutable := filepath.Join(t.TempDir(), "not-executable")
		if err := os.WriteFile(notExecutable, []byte("not executable"), 0600); err != nil {
			t.Fatal(err)
		}
		invalid := map[string]any{"executable": notExecutable, "directory": filepath.Dir(binary)}
		if status, _ := action("restart", map[string]any{"identity": first.Identity, "parameters": invalid}); status == http.StatusOK {
			t.Fatal("restart accepted non-executable file")
		}
		p, err := process.NewProcess(int32(first.Identity.PID))
		if err != nil {
			t.Fatal("invalid restart stopped original")
		}
		started, err := p.CreateTime()
		if err != nil || started != first.Identity.StartedAt {
			t.Fatal("original changed after invalid restart")
		}
	}
	restartAction := "restart"
	restartBody := map[string]any{"identity": first.Identity}
	if runtime.GOOS == "windows" {
		restartAction = "force-restart"
		restartBody["confirmed"] = true
	}
	status, replacement := action(restartAction, restartBody)
	if status != http.StatusOK || replacement.Identity.PID == first.Identity.PID {
		t.Fatalf("restart status %d, replacement %+v", status, replacement.Identity)
	}
	owned = append(owned, replacement.Identity)
	if status, _ := action("force-restart", map[string]any{"identity": replacement.Identity}); status == http.StatusOK {
		t.Fatal("force restart succeeded without confirmation")
	}
	status, forced := action("force-restart", map[string]any{"identity": replacement.Identity, "confirmed": true})
	if status != http.StatusOK || forced.Identity.PID == replacement.Identity.PID {
		t.Fatalf("force restart status %d", status)
	}
	owned = append(owned, forced.Identity)
	p, err := process.NewProcess(int32(second.Identity.PID))
	if err != nil {
		t.Fatalf("unrelated process stopped: %v", err)
	}
	started, err := p.CreateTime()
	if err != nil || started != second.Identity.StartedAt {
		t.Fatal("unrelated process changed")
	}
}

func TestDiscoveredProcessRequiresConfirmationAndRestartParameters(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "process-fixture")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", binary, "../../cmd/process-fixture").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	fixture := exec.Command(binary, "worker")
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fixture.Process.Kill(); _ = fixture.Wait() }()
	p, err := process.NewProcess(int32(fixture.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	started, err := p.CreateTime()
	if err != nil {
		t.Fatal(err)
	}
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.NewWithControl(host.Processes{}, db, control.NewWithServiceLookup(db, func(pid int32) (bool, error) {
		// Hosted runners may put all test children in their service. Only the test-owned fixture is eligible here.
		return pid != int32(fixture.Process.Pid), nil
	})), fstest.MapFS{}))
	defer server.Close()
	action := func(name string, confirmed bool) int {
		t.Helper()
		body := fmt.Sprintf(`{"identity":{"pid":%d,"startedAt":%d},"confirmed":%t}`, fixture.Process.Pid, started, confirmed)
		res, err := server.Client().Post(server.URL+"/api/control/"+name, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(res.Body)
			t.Logf("%s: %s", name, strings.TrimSpace(string(body)))
		}
		return res.StatusCode
	}
	if status := action("stop", false); status == http.StatusOK {
		t.Fatal("unconfirmed stop succeeded")
	}
	if _, err := process.NewProcess(int32(fixture.Process.Pid)); err != nil {
		t.Fatal("unconfirmed stop killed process")
	}
	if status := action("adopt", false); status != http.StatusOK {
		t.Fatalf("adopt: %d", status)
	}
	if status := action("restart", false); status == http.StatusOK {
		t.Fatal("restart without parameters succeeded")
	}
	if _, err := process.NewProcess(int32(fixture.Process.Pid)); err != nil {
		t.Fatal("incomplete restart killed process")
	}
}

func TestListenerLookupStopAndPortReuse(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "process-fixture")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", binary, "../../cmd/process-fixture").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	fixture := exec.Command(binary, "listener")
	stdout, err := fixture.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fixture.Process.Kill(); _ = fixture.Wait() }()
	var port uint32
	if _, err := fmt.Fscan(bufio.NewReader(stdout), &port); err != nil {
		t.Fatal(err)
	}
	p, err := process.NewProcess(int32(fixture.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	started, err := p.CreateTime()
	if err != nil {
		t.Fatal(err)
	}
	parent, err := p.Ppid()
	if err != nil || parent != int32(os.Getpid()) {
		t.Fatalf("parent PID = %d, error %v", parent, err)
	}
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.NewWithControl(host.Processes{}, db, control.NewWithServiceLookup(db, func(pid int32) (bool, error) {
		// Hosted runners may put all test children in their service. Only the test-owned fixture is eligible here.
		return pid != int32(fixture.Process.Pid), nil
	})), fstest.MapFS{}))
	defer server.Close()
	res, err := server.Client().Get(server.URL + "/api/processes")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot []app.Process
	err = json.NewDecoder(res.Body).Decode(&snapshot)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range snapshot {
		if item.PID == int32(fixture.Process.Pid) {
			for _, candidate := range item.Ports {
				if candidate == port {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("listener %d on port %d not found", fixture.Process.Pid, port)
	}
	body := fmt.Sprintf(`{"identity":{"pid":%d,"startedAt":%d},"confirmed":true}`, fixture.Process.Pid, started)
	res, err = server.Client().Post(server.URL+"/api/control/stop", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	responseBody, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("confirmed stop: %s: %s", res.Status, responseBody)
	}
	done := make(chan error, 1)
	go func() { done <- fixture.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("fixture did not exit")
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("port was not released: %v", err)
	}
	listener.Close()
}

func TestServiceAndChangedIdentityAreReadOnly(t *testing.T) {
	db, err := settings.Open(filepath.Join(t.TempDir(), "settings.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
	defer server.Close()
	p, err := process.NewProcess(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	started, err := p.CreateTime()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []struct {
		pid   int
		start int64
	}{{os.Getpid(), started}, {os.Getpid(), started + 1}, {1, started}} {
		for _, action := range []string{"stop", "adopt"} {
			body := fmt.Sprintf(`{"identity":{"pid":%d,"startedAt":%d},"confirmed":true}`, id.pid, id.start)
			res, err := server.Client().Post(server.URL+"/api/control/"+action, "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				t.Fatalf("%s unexpectedly allowed for %d", action, id.pid)
			}
		}
	}
}

func TestManagedLaunchSurvivesServiceReinitialization(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "process-fixture")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", binary, "../../cmd/process-fixture").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	db, err := settings.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
	data, err := json.Marshal(map[string]any{"parameters": map[string]any{"executable": binary, "args": []string{"worker"}, "directory": filepath.Dir(binary)}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := server.Client().Post(server.URL+"/api/control/launch", "application/json", strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	var launch struct {
		Identity struct {
			PID       int32 `json:"pid"`
			StartedAt int64 `json:"startedAt"`
		} `json:"identity"`
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("launch: %s", res.Status)
	}
	if err := json.NewDecoder(res.Body).Decode(&launch); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	defer func() {
		p, err := process.NewProcess(launch.Identity.PID)
		if err == nil {
			started, err := p.CreateTime()
			if err == nil && started == launch.Identity.StartedAt {
				_ = p.Kill()
				waitForFixtureExit(t, launch.Identity.PID, launch.Identity.StartedAt)
			}
		}
	}()
	server.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = settings.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server = httptest.NewServer(web.Handler(app.New(host.Processes{}, db), fstest.MapFS{}))
	defer server.Close()
	res, err = server.Client().Get(server.URL + "/api/control")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var entries []struct {
		Identity struct {
			PID       int32 `json:"pid"`
			StartedAt int64 `json:"startedAt"`
		} `json:"identity"`
		Running           bool `json:"running"`
		GracefulAvailable bool `json:"gracefulAvailable"`
		OutputAvailable   bool `json:"outputAvailable"`
	}
	if err := json.NewDecoder(res.Body).Decode(&entries); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Identity.PID == launch.Identity.PID && entry.Identity.StartedAt == launch.Identity.StartedAt {
			if !entry.Running || entry.GracefulAvailable != (runtime.GOOS != "windows") || entry.OutputAvailable {
				t.Fatalf("unexpected restored state: %+v", entry)
			}
			return
		}
	}
	t.Fatal("managed launch was not restored")
}

func waitForFixtureExit(t *testing.T, pid int32, started int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p, err := process.NewProcess(pid)
		if err != nil {
			return
		}
		actual, err := p.CreateTime()
		if err != nil || actual != started {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("test process %d did not exit", pid)
}
