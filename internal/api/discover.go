package api

import (
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/wildandhya/devrun/internal/engine"
)

// InstanceSummary describes a live running devrun orchestrator discovered on this machine.
type InstanceSummary struct {
	Project      string    `json:"project"`
	ConfigPath   string    `json:"config_path"`
	SocketPath   string    `json:"socket_path"`
	PID          int       `json:"pid"`
	StartedAt    time.Time `json:"started_at"`
	Version      string    `json:"version"`
	TotalProcs   int       `json:"total_processes"`
	ReadyProcs   int       `json:"ready_processes"`
	RunningProcs int       `json:"running_processes"`
	FailedProcs  int       `json:"failed_processes"`
}

// ListInstances scans the temp directory for active devrun sockets and queries their live info.
func ListInstances() []InstanceSummary {
	pattern := filepath.Join(os.TempDir(), "devrun-*.sock")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil
	}

	var out []InstanceSummary
	for _, sock := range matches {
		c := NewClient(sock)
		c.httpClient.Timeout = 500 * time.Millisecond

		info, err := c.Info()
		if err != nil {
			continue
		}

		item := InstanceSummary{
			Project:    info.Project,
			ConfigPath: info.ConfigPath,
			SocketPath: sock,
			PID:        info.PID,
			StartedAt:  info.StartedAt,
			Version:    info.Version,
		}

		if snaps, err := c.Processes(); err == nil {
			item.TotalProcs = len(snaps)
			for _, s := range snaps {
				switch s.Status {
				case engine.StatusReady:
					item.ReadyProcs++
				case engine.StatusRunning, engine.StatusStarting:
					item.RunningProcs++
				case engine.StatusFailed:
					item.FailedProcs++
				}
			}
		}

		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt.Before(out[j].StartedAt)
	})
	return out
}
