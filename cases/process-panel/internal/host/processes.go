package host

import (
	"context"
	"slices"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/shirou/gopsutil/v4/process"
)

type Processes struct{}

func (Processes) List(ctx context.Context) ([]app.Process, error) {
	processes, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}

	snapshot := make([]app.Process, 0, len(processes))
	for _, p := range processes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, err := p.NameWithContext(ctx)
		if err != nil || name == "" {
			// A process may exit or deny access while the snapshot is collected.
			continue
		}
		snapshot = append(snapshot, app.Process{PID: p.Pid, Name: name})
	}
	slices.SortFunc(snapshot, func(a, b app.Process) int { return int(a.PID) - int(b.PID) })
	return snapshot, nil
}
