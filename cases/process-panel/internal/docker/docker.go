package docker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

type Container struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Image   string   `json:"image"`
	State   string   `json:"state"`
	Status  string   `json:"status"`
	Group   string   `json:"group,omitempty"`
	Ports   []string `json:"ports"`
	Actions []string `json:"actions"`
	Usage   *Usage   `json:"usage,omitempty"`
}

type Usage struct {
	CPUPercent  *float64 `json:"cpuPercent,omitempty"`
	MemoryBytes uint64   `json:"memoryBytes"`
}

type Snapshot struct {
	Scope        string      `json:"scope,omitempty"`
	Containers   []Container `json:"containers"`
	Groups       []Group     `json:"groups"`
	DockerError  string      `json:"dockerError,omitempty"`
	ComposeError string      `json:"composeError,omitempty"`
}

var ErrConfirmationRequired = errors.New("confirm the Docker action")

type Service struct {
	actionMu sync.Mutex
}

func engine(ctx context.Context) (*client.Client, string, error) {
	host := os.Getenv("DOCKER_HOST")
	if host == "" || os.Getenv("DOCKER_CONTEXT") != "" {
		if _, err := exec.LookPath("docker"); err == nil {
			output, err := exec.CommandContext(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}").Output()
			if err != nil {
				return nil, "", fmt.Errorf("read Docker context: %w", err)
			}
			host = strings.TrimSpace(string(output))
		} else if os.Getenv("DOCKER_CONTEXT") != "" {
			return nil, "", errors.New("Docker CLI is required to resolve the selected context")
		}
	}
	if host == "" {
		host = client.DefaultDockerHost
	}
	if !strings.HasPrefix(host, "unix:///") && !strings.HasPrefix(host, "npipe:////./pipe/") {
		return nil, "", errors.New("select a local Docker socket or named pipe")
	}
	api, err := client.New(client.WithHost(host))
	return api, host, err
}

func (s *Service) Snapshot(ctx context.Context) Snapshot {
	return s.snapshot(ctx, true)
}

func (s *Service) Inventory(ctx context.Context) Snapshot {
	return s.snapshot(ctx, false)
}

func daemonScope(host string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(host)))
}

func (s *Service) snapshot(ctx context.Context, withDetails bool) Snapshot {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	snapshot := Snapshot{Containers: []Container{}, Groups: []Group{}}
	api, host, err := engine(ctx)
	if err != nil {
		snapshot.DockerError = err.Error()
		return snapshot
	}
	defer api.Close()
	list, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		snapshot.DockerError = err.Error()
		return snapshot
	}
	snapshot.Scope = daemonScope(host)
	snapshot.Groups = groups(host, list.Items)
	if withDetails {
		if _, err := composeStartOptions(ctx, host); err != nil {
			snapshot.ComposeError = err.Error()
		}
	}
	for _, item := range list.Items {
		name := item.ID
		if len(item.Names) != 0 {
			name = strings.TrimPrefix(item.Names[0], "/")
		}
		info := Container{
			ID: item.ID, Name: name, Image: item.Image, State: string(item.State),
			Status: item.Status, Group: item.Labels[projectLabel], Ports: []string{},
			Actions: containerActions(string(item.State)),
		}
		for _, port := range item.Ports {
			mapping := fmt.Sprintf("%d/%s", port.PrivatePort, port.Type)
			if port.PublicPort > 0 {
				binding := net.JoinHostPort(port.IP.String(), strconv.Itoa(int(port.PublicPort)))
				mapping = binding + " → " + mapping
			}
			info.Ports = append(info.Ports, mapping)
		}
		slices.Sort(info.Ports)
		snapshot.Containers = append(snapshot.Containers, info)
	}
	slices.SortFunc(snapshot.Containers, func(a, b Container) int { return strings.Compare(a.Name, b.Name) })
	if withDetails {
		sampleContainers(ctx, api, snapshot.Containers)
	}
	return snapshot
}

func containerActions(state string) []string {
	switch state {
	case "running":
		return []string{"stop", "restart"}
	case "created", "exited":
		return []string{"start"}
	default:
		return []string{}
	}
}

var fullContainerID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (s *Service) ContainerAction(ctx context.Context, id, action string, confirmed bool) error {
	if !confirmed {
		return ErrConfirmationRequired
	}
	return s.containerAction(ctx, "", id, action)
}

func (s *Service) StopManagedContainer(ctx context.Context, scope, id string) error {
	if scope == "" {
		return errors.New("Docker daemon is unavailable")
	}
	return s.containerAction(ctx, scope, id, "stop")
}

func (s *Service) containerAction(ctx context.Context, scope, id, action string) error {
	if !fullContainerID.MatchString(id) {
		return errors.New("invalid container ID")
	}
	s.actionMu.Lock()
	defer s.actionMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	api, host, err := engine(ctx)
	if err != nil {
		return err
	}
	defer api.Close()
	if scope != "" && daemonScope(host) != scope {
		return errors.New("Docker context changed. Review the stop again.")
	}
	result, err := api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	if result.Container.State == nil || !slices.Contains(containerActions(string(result.Container.State.Status)), action) {
		return errors.New("action unavailable in the current container state")
	}
	switch action {
	case "start":
		_, err = api.ContainerStart(ctx, id, client.ContainerStartOptions{})
	case "stop":
		_, err = api.ContainerStop(ctx, id, client.ContainerStopOptions{})
	case "restart":
		_, err = api.ContainerRestart(ctx, id, client.ContainerRestartOptions{})
	}
	return err
}

func sampleContainers(ctx context.Context, api *client.Client, containers []Container) {
	var workers sync.WaitGroup
	queue := make(chan int)
	for range min(len(containers), 8) {
		workers.Go(func() {
			for i := range queue {
				if ctx.Err() == nil && containers[i].State == "running" {
					containers[i].Usage = sampleUsage(ctx, api, containers[i].ID)
				}
			}
		})
	}
	for i := range containers {
		select {
		case queue <- i:
		case <-ctx.Done():
			close(queue)
			workers.Wait()
			return
		}
	}
	close(queue)
	workers.Wait()
}

func sampleUsage(ctx context.Context, api *client.Client, id string) *Usage {
	result, err := api.ContainerStats(ctx, id, client.ContainerStatsOptions{IncludePreviousSample: true})
	if err != nil {
		return nil
	}
	defer result.Body.Close()
	var sample container.StatsResponse
	if json.NewDecoder(result.Body).Decode(&sample) != nil {
		return nil
	}
	usage := &Usage{MemoryBytes: sample.MemoryStats.Usage}
	if sample.MemoryStats.PrivateWorkingSet > 0 {
		usage.MemoryBytes = sample.MemoryStats.PrivateWorkingSet
	} else {
		cache, ok := sample.MemoryStats.Stats["total_inactive_file"]
		if !ok {
			cache = sample.MemoryStats.Stats["inactive_file"]
		}
		if cache < usage.MemoryBytes {
			usage.MemoryBytes -= cache
		}
	}
	current, previous := sample.CPUStats, sample.PreCPUStats
	if current.CPUUsage.TotalUsage >= previous.CPUUsage.TotalUsage {
		used := float64(current.CPUUsage.TotalUsage - previous.CPUUsage.TotalUsage)
		cores := max(current.OnlineCPUs, uint32(len(current.CPUUsage.PercpuUsage)))
		if previous.SystemUsage > 0 && current.SystemUsage > previous.SystemUsage && cores > 0 {
			percent := used / float64(current.SystemUsage-previous.SystemUsage) * float64(cores) * 100
			usage.CPUPercent = &percent
		} else if elapsed := sample.Read.Sub(sample.PreRead); !sample.PreRead.IsZero() && elapsed > 0 && sample.MemoryStats.PrivateWorkingSet > 0 {
			percent := used / float64(elapsed.Nanoseconds()/100) * 100
			usage.CPUPercent = &percent
		}
	}
	return usage
}
