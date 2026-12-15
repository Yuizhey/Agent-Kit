package desktop

import (
	"context"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
)

func (s *Startup) registrationPath() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", s.name+".plist"), err
}

func (s *Startup) registration() (string, error) {
	var plist strings.Builder
	plist.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + s.name + `</string>
<key>RunAtLoad</key><true/>
<key>ProgramArguments</key><array>
`)
	for _, arg := range s.args {
		plist.WriteString("<string>")
		if err := xml.EscapeText(&plist, []byte(arg)); err != nil {
			return "", err
		}
		plist.WriteString("</string>\n")
	}
	plist.WriteString("</array>\n</dict></plist>\n")
	return plist.String(), nil
}

func Notify(ctx context.Context, event app.Notification) error {
	const script = `on run argv
	display notification (item 2 of argv) with title (item 1 of argv) subtitle "Process Panel"
end run`
	return exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script, "--", event.Title, event.Message).Run()
}
