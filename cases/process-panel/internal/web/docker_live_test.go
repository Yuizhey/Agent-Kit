package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/compose"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/docker"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/host"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/web"
)

const dockerFixture = `
services:
  upstream:
    profiles: [test]
    image: python:3.13-slim
    stop_grace_period: 1s
    command: ["sh", "-c", "sleep 2 && exec python -m http.server 8080"]
    healthcheck:
      test: ["CMD", "python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/')"]
      interval: 1s
      timeout: 1s
      retries: 15
  web:
    image: python:3.13-slim
    stop_grace_period: 1s
    depends_on:
      upstream:
        condition: service_healthy
      unused:
        condition: service_started
        required: false
    command:
      - sh
      - -ec
      - |
        python -c "import urllib.request; urllib.request.urlopen('http://upstream:8080/')"
        echo 'upstream ready'
        echo 'fixture diagnostic' >&2
        python -c "print('a' * 8000 + chr(233) + 'b' * 12500)"
        exec python -m http.server 8080
    ports:
      - "127.0.0.1::8080"
    healthcheck:
      test: ["CMD", "python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/')"]
      interval: 1s
      timeout: 1s
      retries: 15
  unused:
    image: python:3.13-slim
    profiles: [manual]
    command: ["sleep", "60"]
`

func TestDockerComposeGroupThroughHTTP(t *testing.T) {
	if os.Getenv("PROCESS_PANEL_DOCKER_TEST") != "1" {
		t.Skip("set PROCESS_PANEL_DOCKER_TEST=1 on a Docker-enabled runner")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(path, []byte(dockerFixture), 0600); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("panel-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	compose := func(ctx context.Context, args ...string) error {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "--profile", "test", "-p", name, "-f", path}, args...)...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w\n%s", err, output)
		}
		return nil
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := compose(ctx, "down", "--timeout", "2"); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	if err := compose(ctx, "create", "--pull", "missing", "upstream", "web"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(web.Handler(app.New(dockerTestProcesses{}, nil), fstest.MapFS{}))
	defer server.Close()
	request := func(method, path, body string, status int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != status {
			defer res.Body.Close()
			detail, _ := io.ReadAll(res.Body)
			t.Fatalf("%s %s: got %d, want %d\n%s", method, path, res.StatusCode, status, detail)
		}
		return res
	}
	snapshot := func() (docker.Group, docker.Container, docker.Container) {
		t.Helper()
		res := request(http.MethodGet, "/api/docker", "", http.StatusOK)
		defer res.Body.Close()
		var result docker.Snapshot
		if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.DockerError != "" || result.ComposeError != "" {
			t.Fatalf("Docker %q, Compose %q", result.DockerError, result.ComposeError)
		}
		var group docker.Group
		for _, candidate := range result.Groups {
			if candidate.Name == name {
				group = candidate
				break
			}
		}
		var upstream, downstream docker.Container
		for _, container := range result.Containers {
			if container.Name == name+"-unused-1" {
				t.Fatal("group action created an unselected service")
			}
			switch container.Name {
			case name + "-upstream-1":
				upstream = container
			case name + "-web-1":
				downstream = container
			}
		}
		if group.Name == "" || group.Error != "" || downstream.ID == "" {
			t.Fatalf("fixture missing or unavailable: %+v", group)
		}
		return group, upstream, downstream
	}
	act := func(target, action string, payload any, status int) {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		request(http.MethodPost, "/api/docker/"+target+"/"+action, string(body), status).Body.Close()
	}
	group, upstream, downstream := snapshot()
	if upstream.State != "created" || downstream.State != "created" {
		t.Fatalf("expected newly created containers, got %s and %s", upstream.State, downstream.State)
	}
	act("groups/"+name, "start", map[string]any{"confirmed": true, "revision": "stale"}, http.StatusConflict)
	approved := map[string]any{"confirmed": true, "revision": group.Revision}
	act("groups/"+name, "start", approved, http.StatusOK)
	assertReady := func() string {
		t.Helper()
		_, upstream, downstream := snapshot()
		if upstream.State != "running" || downstream.State != "running" || downstream.Usage == nil || downstream.Usage.MemoryBytes == 0 || downstream.Usage.CPUPercent == nil {
			t.Fatalf("expected running containers with usage, got %+v and %+v", upstream, downstream)
		}
		if len(downstream.Ports) != 1 || !strings.HasPrefix(downstream.Ports[0], "127.0.0.1:") || !strings.HasSuffix(downstream.Ports[0], " → 8080/tcp") {
			t.Fatalf("unexpected published port: %v", downstream.Ports)
		}
		published, _, _ := strings.Cut(downstream.Ports[0], " → ")
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+published+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("published port returned %s", response.Status)
		}
		return published
	}
	published := assertReady()
	logCtx, stopLogs := context.WithTimeout(ctx, 10*time.Second)
	defer stopLogs()
	req, err := http.NewRequestWithContext(logCtx, http.MethodGet, server.URL+"/api/docker/containers/"+downstream.ID+"/logs", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected log content type: %s", stream.Header.Get("Content-Type"))
	}
	// This access log line can only appear after the SSE connection opens.
	hit, err := http.NewRequestWithContext(logCtx, http.MethodGet, "http://"+published+"/live-log-test", nil)
	if err != nil {
		t.Fatal(err)
	}
	hitResponse, err := server.Client().Do(hit)
	if err != nil {
		t.Fatal(err)
	}
	hitResponse.Body.Close()
	logs := bufio.NewScanner(stream.Body)
	var output bytes.Buffer
	sawReady, sawDiagnostic, sawLive, sawLong := false, false, false, false
	longLine := strings.Repeat("a", 8000) + "é" + strings.Repeat("b", 12500)
	for logs.Scan() {
		line := logs.Text()
		output.WriteString(line + "\n")
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var entry docker.LogLine
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &entry) != nil {
			continue
		}
		sawReady = sawReady || entry.Text == "upstream ready"
		sawDiagnostic = sawDiagnostic || (entry.Text == "fixture diagnostic" && entry.Stderr)
		sawLive = sawLive || (strings.Contains(entry.Text, "GET /live-log-test") && entry.Stderr)
		if strings.HasPrefix(entry.Text, "aaaa") && entry.Text != longLine {
			t.Logf("received %d bytes of %d-byte line (replacement=%t)", len(entry.Text), len(longLine), strings.ContainsRune(entry.Text, '�'))
		}
		sawLong = sawLong || entry.Text == longLine
		if sawReady && sawDiagnostic && sawLive && sawLong {
			break
		}
	}
	if !sawReady || !sawDiagnostic || !sawLive || !sawLong {
		t.Fatalf("missing logs (startup=%t stderr=%t live=%t long=%t): %.1024s (%v)", sawReady, sawDiagnostic, sawLive, sawLong, output.String(), logs.Err())
	}
	stopLogs()
	act("containers/"+downstream.ID, "stop", map[string]any{}, http.StatusBadRequest)
	act("containers/"+downstream.ID, "stop", approved, http.StatusOK)
	_, upstream, downstream = snapshot()
	if upstream.State != "running" || downstream.State != "exited" {
		t.Fatalf("expected isolated stop, got %s and %s", upstream.State, downstream.State)
	}
	act("containers/"+downstream.ID, "start", approved, http.StatusOK)
	act("containers/"+downstream.ID, "restart", approved, http.StatusOK)
	act("groups/"+name, "restart", approved, http.StatusOK)
	assertReady()
	act("groups/"+name, "stop", approved, http.StatusOK)
	_, upstream, downstream = snapshot()
	if upstream.State != "exited" || downstream.State != "exited" {
		t.Fatalf("expected stopped group, got %s and %s", upstream.State, downstream.State)
	}

	act("groups/"+name, "start", approved, http.StatusOK)
	if err := compose(ctx, "rm", "--stop", "--force", "upstream"); err != nil {
		t.Fatal(err)
	}
	group, _, _ = snapshot()
	act("groups/"+name, "restart", map[string]any{"confirmed": true, "revision": group.Revision}, http.StatusConflict)
	_, _, downstream = snapshot()
	if downstream.State != "running" {
		t.Fatalf("restart stopped a container with a missing dependency: %s", downstream.State)
	}
}

func TestProjectGroupStopPreservesSharedDatabase(t *testing.T) {
	if os.Getenv("PROCESS_PANEL_DOCKER_TEST") != "1" {
		t.Skip("set PROCESS_PANEL_DOCKER_TEST=1 on a Docker-enabled runner")
	}
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	const model = `
services:
  app:
    image: postgres:18-alpine3.23
    command: ["sleep", "300"]
    stop_grace_period: 1s
  database:
    image: postgres:18-alpine3.23
    environment:
      POSTGRES_PASSWORD: disposable-test-password
    stop_grace_period: 1s
`
	if err := os.WriteFile(filepath.Join(directory, "compose.yaml"), []byte(model), 0600); err != nil {
		t.Fatal(err)
	}
	name := compose.ProjectName(directory)
	compose := func(args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "-p", name}, args...)...)
		cmd.Dir = directory
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w\n%s", err, output)
		}
		return nil
	}
	t.Cleanup(func() {
		if err := compose("down", "--volumes"); err != nil {
			t.Error(err)
		}
	})
	if err := compose("up", "-d", "--pull", "missing", "database"); err != nil {
		t.Fatal(err)
	}
	manager := control.NewWithServiceLookup(nil, func(int32) (bool, error) { return false, nil })
	panel := app.NewWithControl(host.Processes{}, nil, manager)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); panel.MonitorProjects(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
		for _, entry := range manager.Entries() {
			if entry.Running {
				_ = manager.Stop(entry.Identity, true, false)
			}
		}
	})
	handler := web.Handler(panel, fstest.MapFS{})
	var projects app.Projects
	for _, path := range []string{directory, other} {
		groupRequest(t, handler, "POST", "/api/projects", map[string]string{"directory": path}, &projects, 200)
	}
	primary := projects.Projects[0]
	parameters := control.Parameters{Executable: "docker", Args: []string{"compose", "up", "--pull", "missing"}, Directory: directory}
	groupRequest(t, handler, "PUT", "/api/projects/components", map[string]any{
		"directory": directory, "components": []app.Component{{Name: "Compose", Parameters: parameters, Compose: true}},
	}, nil, 200)
	groupRequest(t, handler, "POST", "/api/projects/actions/start", app.ProjectAction{Directory: directory}, nil, 200)
	var snapshot docker.Snapshot
	var application, database docker.Container
	deadline := time.Now().Add(25 * time.Second)
	for application.State != "running" && time.Now().Before(deadline) {
		groupRequest(t, handler, "GET", "/api/docker", nil, &snapshot, 200)
		for _, container := range snapshot.Containers {
			switch container.Name {
			case name + "-app-1":
				application = container
			case name + "-database-1":
				database = container
			}
		}
		if application.State != "running" {
			time.Sleep(250 * time.Millisecond)
		}
	}
	if application.State != "running" || database.State != "running" {
		t.Fatalf("Compose fixtures are unavailable: %s", snapshot.DockerError)
	}
	groupRequest(t, handler, "PUT", "/api/projects/components", map[string]any{
		"directory": directory, "components": []app.Component{{Name: "Compose", Parameters: parameters}},
	}, nil, 400)
	var preview app.GroupPreview
	previewPath := "/api/group-stop?kind=project&value=" + url.QueryEscape(primary.ID)
	groupRequest(t, handler, "GET", previewPath, nil, &preview, 200)
	if len(preview.Targets) != 0 {
		t.Fatalf("unmanaged containers appeared in the preview: %+v", preview)
	}
	for id, dirs := range map[string][]string{
		application.ID: {directory},
		database.ID:    {directory, projects.Projects[1].Copies[0].Directory},
	} {
		groupRequest(t, handler, "PUT", "/api/projects/container", app.ContainerUpdate{
			Scope: snapshot.Scope, ID: id,
			ContainerSettings: app.ContainerSettings{Managed: true, Directories: dirs},
		}, nil, 200)
	}
	groupRequest(t, handler, "GET", "/api/projects/stop-preview?directory="+url.QueryEscape(directory), nil, nil, 400)
	groupRequest(t, handler, "GET", previewPath, nil, &preview, 200)
	if len(preview.Targets) != 2 {
		t.Fatalf("expected two Compose services in project preview: %+v", preview)
	}
	var selected []string
	for _, target := range preview.Targets {
		if target.Compose != name || target.Shared != (target.Container == database.ID) {
			t.Fatalf("unexpected target: %+v", target)
		}
		if !target.Shared {
			selected = append(selected, target.Key)
		}
	}
	groupRequest(t, handler, "POST", "/api/group-stop", app.GroupStop{
		Scope:   app.StopScope{Kind: "project", Value: primary.ID},
		Preview: preview, Selected: selected, Confirmed: true,
	}, nil, 200)
	if err := compose("exec", "-T", "database", "pg_isready", "-t", "10"); err != nil {
		// The freshly started server can still be initializing.
		deadline := time.Now().Add(15 * time.Second)
		for err != nil && time.Now().Before(deadline) {
			time.Sleep(500 * time.Millisecond)
			err = compose("exec", "-T", "database", "pg_isready", "-t", "10")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	groupRequest(t, handler, "GET", "/api/docker", nil, &snapshot, 200)
	remaining := map[string]string{}
	for _, container := range snapshot.Containers {
		remaining[container.ID] = container.State
	}
	if remaining[application.ID] != "exited" || remaining[database.ID] != "running" {
		t.Fatalf("expected stopped app and running database, got %q and %q", remaining[application.ID], remaining[database.ID])
	}
}
