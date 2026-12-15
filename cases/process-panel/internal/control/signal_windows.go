//go:build windows

package control

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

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

func parentOf(pid int32) (int32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err = windows.Process32First(snapshot, &entry); err != nil {
		return 0, err
	}
	for {
		if entry.ProcessID == uint32(pid) {
			return int32(entry.ParentProcessID), nil
		}
		if err = windows.Process32Next(snapshot, &entry); err != nil {
			return 0, err
		}
	}
}

func prepareProjectCommand(cmd *exec.Cmd) { prepareCommand(cmd) }

func signalProject(p *process.Process, force bool) error {
	if force {
		return p.Kill()
	}
	return gracefulStop(p)
}

func projectGroupAlive(_ int32) bool { return false }

// Windows does not expose a process's console group through process discovery.
func ProcessGroup(_ int32) int32 { return 0 }

// A console break targets a group. Use a single-PID force quit for reviewed stops.
const ReviewedStopForcesPID = true
