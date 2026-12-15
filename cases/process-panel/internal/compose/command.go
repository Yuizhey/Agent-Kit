package compose

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
)

func Suggest(path string) (control.Parameters, bool) {
	for _, file := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		if info, err := os.Stat(filepath.Join(path, file)); err == nil && !info.IsDir() {
			return control.Parameters{Executable: "docker", Args: []string{"compose", "up"}, Directory: path}, true
		}
	}
	return control.Parameters{}, false
}

func Foreground(parameters control.Parameters) bool {
	executable := strings.TrimSuffix(strings.ToLower(filepath.Base(parameters.Executable)), ".exe")
	args := parameters.Args
	switch executable {
	case "docker":
		if len(args) == 0 || args[0] != "compose" {
			return false
		}
		args = args[1:]
	case "docker-compose":
	default:
		return false
	}
	if !slices.Contains(args, "up") {
		return false
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "--detach") || strings.HasPrefix(arg, "--wait") ||
			strings.HasPrefix(arg, "--project-name") || strings.HasPrefix(arg, "-p") ||
			(strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.ContainsRune(arg, 'd')) {
			return false
		}
	}
	return true
}

func ProjectName(workingCopy string) string {
	directoryHash := sha256.Sum256([]byte(workingCopy))
	return fmt.Sprintf("process-panel-%x", directoryHash[:12])
}

func Scoped(parameters control.Parameters, workingCopy string) control.Parameters {
	prefix := []string{"--project-name", ProjectName(workingCopy)}
	executable := strings.TrimSuffix(strings.ToLower(filepath.Base(parameters.Executable)), ".exe")
	if executable == "docker" {
		parameters.Args = append([]string{"compose"}, append(prefix, parameters.Args[1:]...)...)
	} else {
		parameters.Args = append(prefix, parameters.Args...)
	}
	return parameters
}
