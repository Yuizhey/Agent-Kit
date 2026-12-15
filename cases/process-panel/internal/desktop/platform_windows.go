package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unicode/utf16"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func (s *Startup) enabled() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	_, _, err = key.GetStringValue(s.name)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *Startup) setEnabled(enabled bool) error {
	if enabled {
		command := windows.ComposeCommandLine(s.args)
		if len(utf16.Encode([]rune(command))) > 260 {
			return errors.New("move Process Panel or its data to a shorter path before enabling startup")
		}
		key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer key.Close()
		return key.SetStringValue(s.name, command)
	}

	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	err = key.DeleteValue(s.name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

func Notify(ctx context.Context, event app.Notification) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	// Supply notification text through the environment so PowerShell reads it as data.
	const script = `
$ErrorActionPreference = 'Stop'
$appId = 'Yuizhey.ProcessPanel'
$key = "HKCU:\Software\Classes\AppUserModelId\$appId"
if (!(Test-Path $key)) { New-Item -Path $key -Force | Out-Null }
New-ItemProperty -Path $key -Name DisplayName -Value 'Process Panel' -PropertyType String -Force | Out-Null
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType=WindowsRuntime] | Out-Null
$template = [Windows.UI.Notifications.ToastTemplateType]::ToastText02
$xml = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent($template)
$lines = $xml.GetElementsByTagName('text')
$lines.Item(0).InnerText = $env:PROCESS_PANEL_TOAST_TITLE
$lines.Item(1).InnerText = $env:PROCESS_PANEL_TOAST_MESSAGE
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId).Show($toast)
`
	command := exec.CommandContext(ctx, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	command.Env = append(os.Environ(), "PROCESS_PANEL_TOAST_TITLE="+event.Title, "PROCESS_PANEL_TOAST_MESSAGE="+event.Message)
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return command.Run()
}
