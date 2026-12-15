package control

import (
	"fmt"
	"github.com/shirou/gopsutil/v4/process"
	"os"
	"strings"
)

func cgroups(pid int32) (string, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	return string(data), err
}
func isSystemService(pid int32) (bool, error) {
	data, err := cgroups(pid)
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(data, "\n") {
		fields := strings.SplitN(line, ":", 3)
		if len(fields) != 3 {
			continue
		}
		parts := strings.Split(fields[2], "/")
		for i, part := range parts {
			if strings.HasSuffix(part, ".service") {
				if strings.HasPrefix(part, "user@") && i < len(parts)-1 {
					continue
				}
				return true, nil
			}
		}
	}
	return false, nil
}
func samePanelService(pid int32) bool {
	target, err := cgroups(pid)
	if err != nil {
		return false
	}
	own, err := cgroups(int32(os.Getpid()))
	return err == nil && target == own
}

// A shared ancestor inside the panel's service is an execution context, not the service root.
func sharesPanelContext(pid int32) bool {
	ancestors := map[int32]bool{}
	current := int32(os.Getpid())
	for current > 1 {
		ancestors[current] = true
		p, err := process.NewProcess(current)
		if err != nil {
			break
		}
		parent, err := p.Ppid()
		if err != nil || parent <= 1 || parent == current {
			break
		}
		current = parent
	}
	current = pid
	for current > 1 {
		p, err := process.NewProcess(current)
		if err != nil {
			return false
		}
		parent, err := p.Ppid()
		if err != nil || parent <= 1 || parent == current {
			return false
		}
		if ancestors[current] {
			currentGroup, err := cgroups(current)
			if err != nil {
				return false
			}
			parentGroup, err := cgroups(parent)
			return err == nil && currentGroup == parentGroup
		}
		current = parent
	}
	return false
}
