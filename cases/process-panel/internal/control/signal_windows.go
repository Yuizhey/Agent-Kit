//go:build windows

package control

import (
	"fmt"
	"os/exec"
	"syscall"

	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"
)

func prepareCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}
func gracefulStop(p *process.Process) error {
	generate := windows.NewLazySystemDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	result, _, err := generate.Call(1, uintptr(p.Pid)) // CTRL_BREAK_EVENT, directed to the process group.
	if result == 0 {
		return fmt.Errorf("graceful stop unavailable: %w", err)
	}
	return nil
}
