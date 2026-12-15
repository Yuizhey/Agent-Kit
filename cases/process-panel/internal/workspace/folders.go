package workspace

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func Directory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("enter an absolute directory path")
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("path must identify a directory")
	}
	return path, nil
}
func GitPath(ctx context.Context, path, option string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// Only read repository paths. A missing Git installation permits ordinary folders.
	out, err := exec.CommandContext(ctx, "git", "-C", path, "rev-parse", "--path-format=absolute", option).Output()
	if err != nil {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(strings.TrimRight(string(out), "\r\n"))
	if err != nil {
		return ""
	}
	return resolved
}
func Discover(ctx context.Context, parent string, accept func(string)) error {
	children, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !child.IsDir() || strings.HasPrefix(child.Name(), ".") {
			continue
		}
		path := filepath.Join(parent, child.Name())
		for _, marker := range []string{".git", "package.json", "go.mod", "Cargo.toml", "pyproject.toml", "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
			if _, err := os.Stat(filepath.Join(path, marker)); err == nil {
				accept(path)
				break
			}
		}
	}
	return nil
}
func Contains(path, root string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
func GitCommonDirectory(ctx context.Context, path string) string {
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		return ""
	}
	return GitPath(ctx, path, "--git-common-dir")
}
