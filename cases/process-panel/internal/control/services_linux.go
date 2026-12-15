package control

import (
	"fmt"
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
