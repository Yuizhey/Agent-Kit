//go:build !windows

package control

import (
	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/unix"
	"os/exec"
	"syscall"
)

func prepareCommand(_ *exec.Cmd)            {}
func gracefulStop(p *process.Process) error { return p.Terminate() }

func parentOf(pid int32) (int32, error) {
	p, err := process.NewProcess(pid)
	if err != nil {
		return 0, err
	}
	return p.Ppid()
}

func prepareProjectCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func signalProject(p *process.Process, force bool) error {
	group, err := unix.Getpgid(int(p.Pid))
	if err != nil || group != int(p.Pid) {
		return ErrIdentity
	}
	signal := unix.SIGTERM
	if force {
		signal = unix.SIGKILL
	}
	return unix.Kill(-group, signal)
}

func projectGroupAlive(pid int32) bool {
	err := unix.Kill(-int(pid), 0)
	return err == nil || err == unix.EPERM
}

// ProcessGroup identifies the OS process group that a project stop would signal.
func ProcessGroup(pid int32) int32 {
	group, err := unix.Getpgid(int(pid))
	if err != nil {
		return 0
	}
	return int32(group)
}

// Reviewed stops can use Unix signals without affecting an unrelated group.
const ReviewedStopForcesPID = false
