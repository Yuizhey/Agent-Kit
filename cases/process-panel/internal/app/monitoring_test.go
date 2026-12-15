package app

import (
	"testing"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/docker"
)

func TestAttentionReturnsEmptyListWithoutAlerts(t *testing.T) {
	alerts := attention(time.Now(), nil, nil)
	if alerts == nil {
		t.Fatal("expected an empty alert list, got nil")
	}
}

func TestAttentionReportsOnlyRunningContainersAtOneGiB(t *testing.T) {
	containers := []docker.Container{
		{ID: "high", Name: "database", State: "running", Usage: &docker.Usage{MemoryBytes: 1 << 30}},
		{ID: "below", Name: "cache", State: "running", Usage: &docker.Usage{MemoryBytes: (1 << 30) - 1}},
		{ID: "stopped", Name: "old-worker", State: "exited", Usage: &docker.Usage{MemoryBytes: 2 << 30}},
	}

	alerts := attention(time.Now(), nil, containers)
	if len(alerts) != 1 {
		t.Fatalf("expected one high-memory alert, got %+v", alerts)
	}
	alert := alerts[0]
	if alert.Kind != "high-container-memory" || alert.ContainerID != "high" {
		t.Fatalf("unexpected high-memory alert: %+v", alert)
	}
	if alert.Suggestion == "" {
		t.Fatalf("high-memory alert has no suggested action: %+v", alert)
	}
}
