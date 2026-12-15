package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/web"
)

func TestDockerUnavailableLeavesProcessesAvailable(t *testing.T) {
	socket := "unix://" + filepath.Join(t.TempDir(), "missing.sock")
	if runtime.GOOS == "windows" {
		socket = "npipe:////./pipe/process-panel-test-missing"
	}
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", socket)
	handler := web.Handler(app.New(dockerTestProcesses{}, nil), fstest.MapFS{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/api/docker", nil))
	var snapshot struct {
		DockerError string
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &snapshot) != nil || snapshot.DockerError == "" {
		t.Fatalf("expected Docker availability message, got %d %s", response.Code, response.Body)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/api/processes", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("process discovery failed: %d %s", response.Code, response.Body)
	}
}

type dockerTestProcesses struct{}

func (dockerTestProcesses) List(context.Context) ([]app.Process, error) {
	return []app.Process{}, nil
}
