package tui

import (
	"context"
	"sync"

	"github.com/wildandhya/devrun/internal/api"
	"github.com/wildandhya/devrun/internal/engine"
)

// Controller abstracts local (*engine.Manager) and remote (*api.Client) orchestrators for the TUI.
type Controller interface {
	ProjectName() string
	IsRemote() bool
	Snapshots() []engine.ProcessSnapshot
	Snapshot(name string) (engine.ProcessSnapshot, bool)
	ProcessLogs(name string) []engine.LogEntry
	AllLogs() []engine.LogEntry
	Timeline() []engine.TimelineEntry
	StartProcess(name string) error
	StopProcess(name string) error
	RestartProcess(name string) error
	RestartAll()
	ClearLogs(name string)
	Subscribe() (<-chan engine.Event, func())
}

// LocalController adapts *engine.Manager to Controller.
type LocalController struct {
	mgr *engine.Manager
}

func NewLocalController(mgr *engine.Manager) *LocalController {
	return &LocalController{mgr: mgr}
}

func (l *LocalController) ProjectName() string { return l.mgr.Config().Project.Name }
func (l *LocalController) IsRemote() bool      { return false }
func (l *LocalController) Snapshots() []engine.ProcessSnapshot {
	return l.mgr.Snapshots()
}
func (l *LocalController) Snapshot(name string) (engine.ProcessSnapshot, bool) {
	return l.mgr.Snapshot(name)
}
func (l *LocalController) ProcessLogs(name string) []engine.LogEntry {
	return l.mgr.ProcessLogs(name)
}
func (l *LocalController) AllLogs() []engine.LogEntry {
	return l.mgr.AllLogs()
}
func (l *LocalController) Timeline() []engine.TimelineEntry {
	return l.mgr.Timeline()
}
func (l *LocalController) StartProcess(name string) error   { return l.mgr.StartProcess(name) }
func (l *LocalController) StopProcess(name string) error    { return l.mgr.StopProcess(name) }
func (l *LocalController) RestartProcess(name string) error { return l.mgr.RestartProcess(name) }
func (l *LocalController) RestartAll()                      { l.mgr.RestartAll() }
func (l *LocalController) ClearLogs(name string)            { l.mgr.ClearLogs(name) }
func (l *LocalController) Subscribe() (<-chan engine.Event, func()) {
	ch := l.mgr.Subscribe()
	return ch, func() { l.mgr.Unsubscribe(ch) }
}

// RemoteController adapts *api.Client to Controller for `devrun attach`.
type RemoteController struct {
	client      *api.Client
	projectName string

	mu      sync.RWMutex
	snaps   []engine.ProcessSnapshot
	allLogs *engine.LogBuffer
	logs    map[string]*engine.LogBuffer
}

func NewRemoteController(client *api.Client) (*RemoteController, error) {
	info, err := client.Info()
	if err != nil {
		return nil, err
	}
	snaps, err := client.Processes()
	if err != nil {
		return nil, err
	}

	rc := &RemoteController{
		client:      client,
		projectName: info.Project,
		snaps:       snaps,
		allLogs:     engine.NewLogBuffer(10000),
		logs:        make(map[string]*engine.LogBuffer),
	}

	// Preload recent logs for every process.
	if all, err := client.Logs(api.LogsQuery{Tail: 2000}); err == nil {
		for _, e := range all {
			rc.allLogs.Append(e)
			buf := rc.getOrCreateBuf(e.Process)
			buf.Append(e)
		}
	}
	return rc, nil
}

func (r *RemoteController) getOrCreateBuf(proc string) *engine.LogBuffer {
	buf, ok := r.logs[proc]
	if !ok {
		buf = engine.NewLogBuffer(5000)
		r.logs[proc] = buf
	}
	return buf
}

func (r *RemoteController) ProjectName() string { return r.projectName }
func (r *RemoteController) IsRemote() bool      { return true }

func (r *RemoteController) Snapshots() []engine.ProcessSnapshot {
	if snaps, err := r.client.Processes(); err == nil {
		r.mu.Lock()
		r.snaps = snaps
		r.mu.Unlock()
		return snaps
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]engine.ProcessSnapshot(nil), r.snaps...)
}

func (r *RemoteController) Snapshot(name string) (engine.ProcessSnapshot, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, s := range r.snaps {
		if s.Name == name {
			return s, true
		}
	}
	return engine.ProcessSnapshot{}, false
}

func (r *RemoteController) ProcessLogs(name string) []engine.LogEntry {
	r.mu.RLock()
	buf := r.logs[name]
	r.mu.RUnlock()
	if buf == nil {
		return nil
	}
	return buf.Entries()
}

func (r *RemoteController) AllLogs() []engine.LogEntry {
	return r.allLogs.Entries()
}

func (r *RemoteController) Timeline() []engine.TimelineEntry {
	tl, err := r.client.Timeline()
	if err != nil {
		return nil
	}
	return tl
}

func (r *RemoteController) StartProcess(name string) error   { return r.client.StartProcess(name) }
func (r *RemoteController) StopProcess(name string) error    { return r.client.StopProcess(name) }
func (r *RemoteController) RestartProcess(name string) error { return r.client.RestartProcess(name) }
func (r *RemoteController) RestartAll()                      { _ = r.client.RestartAll() }
func (r *RemoteController) ClearLogs(name string) {
	_ = r.client.ClearLogs(name)
	r.mu.Lock()
	defer r.mu.Unlock()
	if name == "" {
		r.allLogs.Clear()
		for _, b := range r.logs {
			b.Clear()
		}
	} else if b, ok := r.logs[name]; ok {
		b.Clear()
	}
}

func (r *RemoteController) Subscribe() (<-chan engine.Event, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan engine.Event, 256)

	go func() {
		defer close(out)
		evCh, err := r.client.StreamEvents(ctx)
		if err != nil {
			return
		}
		for ev := range evCh {
			if ev.Type == engine.EventLog && ev.Log != nil {
				r.mu.Lock()
				r.allLogs.Append(*ev.Log)
				r.getOrCreateBuf(ev.Log.Process).Append(*ev.Log)
				r.mu.Unlock()
			}
			select {
			case out <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()

	return out, cancel
}
