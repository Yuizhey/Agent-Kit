package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
)

func (s *Startup) registrationPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "autostart", s.name+".desktop"), err
}

func (s *Startup) registration() (string, error) {
	if strings.Contains(s.args[0], "=") {
		return "", errors.New("move Process Panel to a path without '=' before enabling startup")
	}
	// The desktop entry reader unescapes the value before parsing the quoted arguments.
	escape := strings.NewReplacer("\\", "\\\\\\\\", "\"", "\\\\\"", "$", "\\\\$", "`", "\\\\`",
		"%", "%%", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	args := make([]string, len(s.args))
	for i, arg := range s.args {
		args[i] = "\"" + escape.Replace(arg) + "\""
	}
	return "[Desktop Entry]\nType=Application\nName=Process Panel\nTerminal=false\nExec=" + strings.Join(args, " ") + "\n", nil
}

func Notify(ctx context.Context, event app.Notification) error {
	return exec.CommandContext(ctx, "notify-send", "--app-name=Process Panel", "--", event.Title, event.Message).Run()
}
