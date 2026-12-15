package host

import (
	"context"
	"slices"
	"strings"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	netinfo "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

type Processes struct{}

func (Processes) Resources(ctx context.Context) (float64, uint64, error) {
	usage, err := cpu.PercentWithContext(ctx, 0, false)
	if err != nil {
		return 0, 0, err
	}
	memory, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return 0, 0, err
	}
	var percent float64
	if len(usage) > 0 {
		percent = usage[0]
	}
	return percent, memory.Used, nil
}

func (Processes) List(ctx context.Context) ([]app.Process, error) {
	processes, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}

	portsByPID := map[int32][]uint32{}
	if connections, err := netinfo.ConnectionsWithContext(ctx, "tcp"); err == nil {
		for _, c := range connections {
			if c.Status == "LISTEN" && c.Laddr.Port != 0 && !slices.Contains(portsByPID[c.Pid], c.Laddr.Port) {
				portsByPID[c.Pid] = append(portsByPID[c.Pid], c.Laddr.Port)
			}
		}
	}
	snapshot := make([]app.Process, 0, len(processes))
	for _, p := range processes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, _ := p.NameWithContext(ctx)
		if name == "" {
			name = "Unknown"
		}
		parent, _ := p.PpidWithContext(ctx)
		started, _ := p.CreateTimeWithContext(ctx)
		cpu, _ := p.TimesWithContext(ctx)
		memory, _ := p.MemoryInfoWithContext(ctx)
		cwd, _ := p.CwdWithContext(ctx)
		command, _ := p.CmdlineWithContext(ctx)
		lower := strings.ToLower(name + " " + command)
		development := false
		for _, term := range []string{"node", "npm", "vite", "python", "ruby", "go run", "cargo", "java", "worker", "process-fixture"} {
			if strings.Contains(lower, term) {
				development = true
				break
			}
		}
		ports := portsByPID[p.Pid]
		if ports == nil {
			ports = []uint32{}
		}
		var memoryBytes uint64
		if memory != nil {
			memoryBytes = memory.RSS
		}
		var cpuTime float64
		if cpu != nil {
			cpuTime = cpu.User + cpu.System
		}
		snapshot = append(snapshot, app.Process{PID: p.Pid, Name: name, ParentPID: parent, StartedAt: started, WorkingDirectory: cwd, Command: command, LaunchSource: "Unknown", LikelyDevelopment: development, Ports: ports, MemoryBytes: memoryBytes, CPUTimeSeconds: cpuTime})
	}
	attributeProcesses(ctx, processes, snapshot)
	slices.SortFunc(snapshot, func(a, b app.Process) int { return int(a.PID) - int(b.PID) })
	return snapshot, nil
}

func (Processes) LaunchParameters(ctx context.Context, id control.Identity, directory string) *control.Parameters {
	proc, err := process.NewProcessWithContext(ctx, id.PID)
	if err != nil {
		return nil
	}
	args, err := proc.CmdlineSliceWithContext(ctx)
	if err != nil || len(args) == 0 {
		return nil
	}
	started, err := proc.CreateTimeWithContext(ctx)
	if err != nil || started != id.StartedAt {
		return nil
	}
	return &control.Parameters{Executable: args[0], Args: args[1:], Directory: directory}
}
