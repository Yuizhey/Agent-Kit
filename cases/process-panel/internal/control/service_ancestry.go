//go:build darwin || windows

package control

import (
	"github.com/shirou/gopsutil/v4/process"
	"os"
)

func belongsToService(pid int32, roots map[int32]bool) (bool, error) {
	ancestors := map[int32]bool{}
	current := int32(os.Getpid())
	for current > 1 {
		ancestors[current] = true
		p, err := process.NewProcess(current)
		if err != nil {
			break
		}
		parent, err := p.Ppid()
		if err != nil || parent <= 0 || parent == current {
			break
		}
		current = parent
	}
	current = pid
	for current > 1 {
		if roots[current] {
			return true, nil
		}
		if ancestors[current] {
			return false, nil
		}
		p, err := process.NewProcess(current)
		if err != nil {
			return false, err
		}
		parent, err := p.Ppid()
		if err != nil {
			return false, err
		}
		if parent <= 0 || parent == current {
			return false, nil
		}
		current = parent
	}
	return false, nil
}
func samePanelService(_ int32) bool   { return false }
func sharesPanelContext(_ int32) bool { return false }
