package control

import (
	"fmt"
	"os"
	"path"
	"strings"
)

func isSystemService(pid int32) (bool, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.SplitN(line, ":", 3)
		if len(fields) == 3 && strings.HasSuffix(path.Base(fields[2]), ".service") {
			return true, nil
		}
	}
	return false, nil
}
