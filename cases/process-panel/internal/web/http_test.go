package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
