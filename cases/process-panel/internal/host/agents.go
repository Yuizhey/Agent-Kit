package host

import (
	"context"
	"os"
	"strings"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/shirou/gopsutil/v4/process"
)

func attributeProcesses(ctx context.Context, processes []*process.Process, snapshot []app.Process) {
	byPID := make(map[int32]app.Process, len(snapshot))
	for _, proc := range snapshot {
		byPID[proc.PID] = proc
	}
	for i := range snapshot {
		proc := &snapshot[i]
		if parent, ok := byPID[proc.ParentPID]; ok && parent.PID != proc.PID {
			proc.ParentStartedAt = parent.StartedAt
		}
		child := *proc
		for depth := 0; depth < 64; depth++ {
			parent, ok := byPID[child.ParentPID]
			if !ok || parent.PID == int32(os.Getpid()) || parent.StartedAt == 0 || child.StartedAt == 0 || parent.StartedAt > child.StartedAt || parent.PID == child.PID {
				break
			}
			name := strings.TrimSuffix(strings.ToLower(parent.Name), ".exe")
			switch name {
			case "codex", "codex-app-server":
				proc.Agent = "Codex"
			case "claude":
				proc.Agent = "Claude"
			case "terminal", "iterm2", "bash", "zsh", "fish", "powershell", "pwsh":
				proc.LaunchSource = "Terminal"
			}
			if proc.Agent != "" {
				proc.AgentProcess = app.ProcessID{PID: parent.PID, StartedAt: parent.StartedAt}
				break
			}
			child = parent
		}
		// A session marker must come from this process. An ancestor may serve several sessions.
		if proc.Agent != "" || proc.LikelyDevelopment {
			if env, err := processes[i].EnvironWithContext(ctx); err == nil {
				applySession(proc, env)
			}
		}
		if proc.Agent != "" {
			proc.LaunchSource = "Agent (" + proc.Agent + ")"
		}
	}
}

func applySession(proc *app.Process, env []string) {
	var agent, session string
	for _, item := range env {
		key, value, _ := strings.Cut(item, "=")
		switch key {
		case "CODEX_THREAD_ID":
			key = "Codex"
		case "CLAUDE_CODE_SESSION_ID":
			key = "Claude"
		default:
			continue
		}
		if proc.Agent != "" && proc.Agent != key || !validSession(value) {
			continue
		}
		if agent != "" && (agent != key || session != value) {
			return
		}
		agent, session = key, value
	}
	if agent != "" {
		proc.Agent, proc.Session = agent, session
	}
}

func validSession(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_') {
			return false
		}
	}
	return true
}
