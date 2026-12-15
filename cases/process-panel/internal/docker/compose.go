package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const projectLabel = "com.docker.compose.project"

type Group struct {
	Name      string   `json:"name"`
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
	Services  []string `json:"services"`
	Revision  string   `json:"revision"`
	Error     string   `json:"error,omitempty"`
	envFiles  []string
	members   []string
}

var composeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func groups(host string, items []container.Summary) []Group {
	byName := map[string]*Group{}
	for _, item := range items {
		labels := item.Labels
		name := labels[projectLabel]
		if name == "" || strings.EqualFold(labels["com.docker.compose.oneoff"], "true") {
			continue
		}
		dir := labels[projectLabel+".working_dir"]
		files := splitLabel(labels[projectLabel+".config_files"])
		envFiles := splitLabel(labels[projectLabel+".environment_file"])
		group := byName[name]
		if group == nil {
			group = &Group{Name: name, Directory: dir, Files: files, envFiles: envFiles}
			byName[name] = group
		}
		if dir != group.Directory || !slices.Equal(files, group.Files) || !slices.Equal(envFiles, group.envFiles) {
			group.Error = "Containers report different Compose configurations."
		}
		service := labels["com.docker.compose.service"]
		if !composeName.MatchString(service) || !composeName.MatchString(name) {
			group.Error = "Compose project or service name is invalid."
		}
		if !slices.Contains(group.Services, service) {
			group.Services = append(group.Services, service)
		}
		group.members = append(group.members, item.ID)
	}
	groups := make([]Group, 0, len(byName))
	for _, group := range byName {
		if group.Error == "" {
			group.Error = group.checkFiles()
		}
		slices.Sort(group.Services)
		slices.Sort(group.members)
		hash := sha256.New()
		for _, fields := range [][]string{{host, group.Name, group.Directory}, group.Files, group.envFiles, group.members} {
			for _, field := range fields {
				fmt.Fprintf(hash, "%q\n", field)
			}
			fmt.Fprintln(hash)
		}
		group.Revision = hex.EncodeToString(hash.Sum(nil))
		groups = append(groups, *group)
	}
	slices.SortFunc(groups, func(a, b Group) int { return strings.Compare(a.Name, b.Name) })
	return groups
}

func splitLabel(value string) []string {
	if value == "" {
		return []string{}
	}
	return strings.Split(value, ",")
}

func (g Group) checkFiles() string {
	if !filepath.IsAbs(g.Directory) || len(g.Files) == 0 {
		return "Compose configuration paths are unavailable."
	}
	if info, err := os.Stat(g.Directory); err != nil || !info.IsDir() {
		return "Compose working directory is unavailable."
	}
	for _, path := range slices.Concat(g.Files, g.envFiles) {
		if !filepath.IsAbs(path) {
			return "Compose configuration paths must be local and absolute."
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return "A Compose configuration or environment file is unavailable."
		}
	}
	return ""
}

func composeCommand(ctx context.Context, host string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--host", host, "compose"}, args...)...)
	// Pin the CLI and SDK to the same daemon and preserve the group's orphan containers.
	cmd.Env = append(os.Environ(), "DOCKER_CONTEXT=", "COMPOSE_REMOVE_ORPHANS=false", "COMPOSE_IGNORE_ORPHANS=true", "COMPOSE_PROFILES=")
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func composeStartOptions(ctx context.Context, host string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	help, err := composeCommand(ctx, host, "start", "--help").Output()
	if err != nil {
		return nil, fmt.Errorf("Docker Compose unavailable: %w", err)
	}
	// Older Compose releases apply dependency readiness during start but have no final health wait.
	if strings.Contains(string(help), "--wait-timeout") {
		return []string{"--wait", "--wait-timeout", "90"}, nil
	}
	return nil, nil
}

func (s *Service) GroupAction(ctx context.Context, name, revision, action string, confirmed bool) error {
	if !confirmed {
		return ErrConfirmationRequired
	}
	if !slices.Contains([]string{"start", "stop", "restart"}, action) {
		return errors.New("unknown Compose action")
	}
	s.actionMu.Lock()
	defer s.actionMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	api, host, err := engine(ctx)
	if err != nil {
		return err
	}
	defer api.Close()
	list, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return err
	}
	for _, group := range groups(host, list.Items) {
		if group.Name != name {
			continue
		}
		if group.Revision != revision {
			return errors.New("Compose group changed. Review it again before continuing.")
		}
		if group.Error != "" {
			return errors.New(group.Error)
		}
		return group.run(ctx, host, action)
	}
	return errors.New("Compose group is no longer available")
}

func (g Group) run(ctx context.Context, host, action string) error {
	base := []string{"--profile", "*", "--project-name", g.Name, "--project-directory", g.Directory}
	for _, file := range g.Files {
		base = append(base, "--file", file)
	}
	for _, file := range g.envFiles {
		base = append(base, "--env-file", file)
	}
	run := func(args ...string) ([]byte, error) {
		cmd := composeCommand(ctx, host, slices.Concat(base, args)...)
		cmd.Dir = g.Directory
		output, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return nil, fmt.Errorf("Compose %s failed: %w\n%s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
			}
			return nil, fmt.Errorf("Compose %s failed: %w", args[0], err)
		}
		return output, nil
	}
	var options []string
	if action != "stop" {
		var err error
		options, err = composeStartOptions(ctx, host)
		if err != nil {
			return err
		}
		// Compose resolves the dependency closure. Check it before a restart stops anything.
		model, err := run(append([]string{"config", "--format", "json", "--"}, g.Services...)...)
		if err != nil {
			return err
		}
		complete, err := g.checkStartServices(model)
		if err != nil {
			return err
		}
		if !complete {
			// A project-wide wait also waits for absent optional services.
			options = nil
		}
	}
	if action == "stop" || action == "restart" {
		if _, err := run(append([]string{"stop", "--"}, g.Services...)...); err != nil || action == "stop" {
			return err
		}
	}
	// Compose applies dependency conditions while bringing services back up.
	_, err := run(slices.Concat([]string{"start"}, options, []string{"--"}, g.Services)...)
	if err != nil && action == "restart" {
		return fmt.Errorf("Compose stopped the group but could not fully start it: %w", err)
	}
	return err
}

func (g Group) checkStartServices(model []byte) (bool, error) {
	var config struct {
		Services map[string]struct {
			Scale     *int `json:"scale"`
			DependsOn map[string]struct {
				Required *bool `json:"required"`
			} `json:"depends_on"`
			Deploy struct {
				Replicas *int `json:"replicas"`
			} `json:"deploy"`
		} `json:"services"`
	}
	if err := json.Unmarshal(model, &config); err != nil {
		return false, fmt.Errorf("could not read the Compose service configuration: %w", err)
	}
	for _, name := range g.Services {
		service, ok := config.Services[name]
		if !ok {
			return false, fmt.Errorf("Compose configuration no longer includes service %q", name)
		}
		for _, dependency := range slices.Sorted(maps.Keys(service.DependsOn)) {
			rule := service.DependsOn[dependency]
			if rule.Required != nil && !*rule.Required || slices.Contains(g.Services, dependency) {
				continue
			}
			target := config.Services[dependency]
			if target.Deploy.Replicas != nil && *target.Deploy.Replicas == 0 || target.Scale != nil && *target.Scale == 0 {
				continue
			}
			return false, fmt.Errorf("Compose service %q needs a container for %q", name, dependency)
		}
	}
	return len(g.Services) == len(config.Services), nil
}

func (g Group) HasContainer(id string) bool {
	return slices.Contains(g.members, id)
}
