//go:build !windows

package control

import (
	"github.com/shirou/gopsutil/v4/process"
	"os/exec"
)

func prepareCommand(_ *exec.Cmd)            {}
func gracefulStop(p *process.Process) error { return p.Terminate() }
