package control

import (
	"bufio"
	"bytes"
	"os/exec"
	"strconv"
	"strings"
)

func isSystemService(pid int32) (bool, error) {
	output, err := exec.Command("/bin/launchctl", "list").Output()
	if err != nil {
		return false, err
	}
	roots := map[int32]bool{}
	scan := bufio.NewScanner(bytes.NewReader(output))
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) < 3 || strings.HasPrefix(fields[2], "application.") {
			continue
		}
		value, err := strconv.ParseInt(fields[0], 10, 32)
		if err == nil {
			roots[int32(value)] = true
		}
	}
	if err := scan.Err(); err != nil {
		return false, err
	}
	return belongsToService(pid, roots)
}
