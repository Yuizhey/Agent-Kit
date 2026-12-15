//go:build !windows

package control

import (
	"github.com/shirou/gopsutil/v4/process"
	"os/exec"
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
