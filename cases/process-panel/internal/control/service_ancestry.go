//go:build darwin || windows

package control

import (
	"os"
)

func belongsToService(pid int32, roots map[int32]bool) (bool, error) {
	current := pid
	for current > 1 {
		if roots[current] {
			return true, nil
		}
		parent, err := parentOf(current)
		if err != nil {
			return false, err
		}
		if parent == int32(os.Getpid()) || parent <= 0 || parent == current {
			return false, nil
		}
		current = parent
	}
	return false, nil
}
func samePanelService(_ int32) bool { return false }
