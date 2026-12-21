package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/wildandhya/devrun/internal/config"
	"github.com/wildandhya/devrun/internal/metrics"
)

type managedProc struct {
	cfg    *config.ProcessConfig
	logs   *LogBuffer
	mu     sync.RWMutex
	snap   ProcessSnapshot
	cancel context.CancelFunc
	done   chan struct{}
	cmd    *exec.Cmd
	pgid   int
}

// Manager orchestrates all configured processes, dependencies, probes, and log streams.
type Manager struct {
	cfg     *config.Config
	dag     *DAG
	procs   map[string]*managedProc
	allLogs *LogBuffer
	seq     atomic.Uint64

	rootCtx    context.Context
	rootCancel context.CancelFunc

	subMu       sync.RWMutex
	subscribers map[chan Event]struct{}

	stateMu     sync.Mutex
	stateNotify chan struct{}

	startMu     sync.RWMutex
	startedAt   time.Time
	bgOnce      sync.Once

	wg sync.WaitGroup
}

// NewManager creates a process orchestrator for the given validated config.
func NewManager(cfg *config.Config) (*Manager, error) {
	dag, err := BuildDAG(cfg)
	if err != nil {
		return nil, err
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	m := &Manager{
		cfg:         cfg,
		dag:         dag,
		procs:       make(map[string]*managedProc, len(cfg.Processes)),
		allLogs:     NewLogBuffer(cfg.Project.LogBufferLines * 2),
		rootCtx:     rootCtx,
		rootCancel:  rootCancel,
		subscribers: make(map[chan Event]struct{}),
		stateNotify: make(chan struct{}),
	}

	for name, pcfg := range cfg.Processes {
		status := StatusPending
		if pcfg.Disabled {
			status = StatusDisabled
		} else if !cfg.ShouldAutoStart(pcfg) {
			status = StatusStopped
		}
		m.procs[name] = &managedProc{
			cfg:  pcfg,
			logs: NewLogBuffer(cfg.Project.LogBufferLines),
			snap: ProcessSnapshot{
				Name:        name,
				Group:       pcfg.Group,
				Description: pcfg.Description,
				Status:      status,
			},
		}
	}

	return m, nil
}

// Config returns the underlying configuration.
func (m *Manager) Config() *config.Config { return m.cfg }

// DAG returns the resolved dependency graph.
func (m *Manager) DAG() *DAG { return m.dag }

// StartedAt returns the timestamp when StartAll was invoked.
func (m *Manager) StartedAt() time.Time {
	m.startMu.RLock()
	defer m.startMu.RUnlock()
	return m.startedAt
}

// Subscribe registers a listener channel for engine events.
func (m *Manager) Subscribe() chan Event {
	ch := make(chan Event, 256)
	m.subMu.Lock()
	m.subscribers[ch] = struct{}{}
	m.subMu.Unlock()
	return ch
}

// Unsubscribe removes a listener channel.
func (m *Manager) Unsubscribe(ch chan Event) {
	m.subMu.Lock()
	delete(m.subscribers, ch)
	m.subMu.Unlock()
}

func (m *Manager) publish(ev Event) {
	m.subMu.RLock()
	for ch := range m.subscribers {
		select {
		case ch <- ev:
		default:
			// Drop if subscriber is slow to avoid blocking process I/O.
		}
	}
	m.subMu.RUnlock()
}

func (m *Manager) broadcastStateChange() {
	m.stateMu.Lock()
	close(m.stateNotify)
	m.stateNotify = make(chan struct{})
	m.stateMu.Unlock()
}

func (m *Manager) stateChangedCh() <-chan struct{} {
	m.stateMu.Lock()
	ch := m.stateNotify
	m.stateMu.Unlock()
	return ch
}

// StartAll launches all enabled processes respecting DAG dependencies.
func (m *Manager) StartAll() {
	m.startMu.Lock()
	m.startedAt = time.Now()
	m.startMu.Unlock()

	m.startBackgroundServices()

	for _, name := range m.dag.Order {
		mp := m.procs[name]
		if !m.cfg.ShouldAutoStart(mp.cfg) {
			continue
		}
		m.launchProcess(mp, true)
	}
}

func (m *Manager) startBackgroundServices() {
	m.bgOnce.Do(func() {
		collector := metrics.NewCollector(time.Second, func() map[string]int {
			out := make(map[string]int, len(m.procs))
			for name, mp := range m.procs {
				mp.mu.RLock()
				out[name] = mp.snap.PID
				mp.mu.RUnlock()
			}
			return out
		}, func(name string, s metrics.Sample) {
			mp, ok := m.procs[name]
			if !ok {
				return
			}
			mp.mu.Lock()
			mp.snap.CPUPercent = s.CPUPercent
			mp.snap.MemBytes = s.MemBytes
			mp.snap.Ports = s.Ports
			mp.snap.CPUHistory = s.CPUHistory
			mp.snap.MemHistory = s.MemHistory
			mp.mu.Unlock()
		})

		m.wg.Add(2)
		go func() {
			defer m.wg.Done()
			collector.Run(m.rootCtx)
		}()
		go func() {
			defer m.wg.Done()
			NewWatcher(m, 300*time.Millisecond).Run(m.rootCtx)
		}()
	})
}

// StartProcess starts a single process (without waiting for dependencies unless waitDeps is desired).
func (m *Manager) StartProcess(name string) error {
	mp, ok := m.procs[name]
	if !ok {
		return fmt.Errorf("unknown process %q", name)
	}
	mp.mu.RLock()
	active := mp.done != nil
	mp.mu.RUnlock()
	if active {
		return nil
	}
	m.launchProcess(mp, false)
	return nil
}

// StopProcess gracefully stops a single running process and its process group.
func (m *Manager) StopProcess(name string) error {
	mp, ok := m.procs[name]
	if !ok {
		return fmt.Errorf("unknown process %q", name)
	}

	mp.mu.Lock()
	cancel := mp.cancel
	done := mp.done
	pgid := mp.pgid
	if cancel != nil {
		mp.snap.Status = StatusStopping
		snapCopy := mp.snap
		mp.mu.Unlock()
		m.publish(Event{Type: EventStatus, Process: name, Snapshot: &snapCopy})
		m.broadcastStateChange()
		cancel()
	} else {
		mp.mu.Unlock()
		return nil
	}

	if pgid > 0 {
		m.terminateGroup(pgid, mp.cfg)
	}
	if done != nil {
		<-done
	}
	return nil
}

// RestartProcess stops (if active) and starts a process again.
func (m *Manager) RestartProcess(name string) error {
	if err := m.StopProcess(name); err != nil {
		return err
	}
	return m.StartProcess(name)
}

// RestartAll restarts every auto-start enabled process in DAG order.
func (m *Manager) RestartAll() {
	var wg sync.WaitGroup
	for _, name := range m.dag.Order {
		mp := m.procs[name]
		if !m.cfg.ShouldAutoStart(mp.cfg) {
			continue
		}
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			_ = m.StopProcess(n)
		}(name)
	}
	wg.Wait()
	m.StartAll()
}

// StopAll gracefully stops every running process and waits for cleanup.
func (m *Manager) StopAll() {
	m.rootCancel()

	// Send termination signals in parallel across all active process groups.
	var stopWg sync.WaitGroup
	for _, mp := range m.procs {
		mp.mu.RLock()
		pgid := mp.pgid
		cancel := mp.cancel
		mp.mu.RUnlock()
		if cancel != nil {
			cancel()
		}
		if pgid > 0 {
			stopWg.Add(1)
			go func(p int, cfg *config.ProcessConfig) {
				defer stopWg.Done()
				m.terminateGroup(p, cfg)
			}(pgid, mp.cfg)
		}
	}
	stopWg.Wait()
	m.wg.Wait()
	m.publish(Event{Type: EventShutdown})
}

func (m *Manager) terminateGroup(pgid int, pcfg *config.ProcessConfig) {
	sig := parseSignal(pcfg.ShutdownSignal)
	_ = syscall.Kill(-pgid, sig)

	timeout := m.cfg.EffectiveShutdownTimeout(pcfg)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); err != nil {
			// Process group no longer exists.
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Escalate to SIGKILL on the entire process group.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

func parseSignal(name string) syscall.Signal {
	switch strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(name), "SIG")) {
	case "INT":
		return syscall.SIGINT
	case "KILL":
		return syscall.SIGKILL
	case "HUP":
		return syscall.SIGHUP
	case "QUIT":
		return syscall.SIGQUIT
	default:
		return syscall.SIGTERM
	}
}

func (m *Manager) launchProcess(mp *managedProc, waitDeps bool) {
	ctx, cancel := context.WithCancel(m.rootCtx)
	done := make(chan struct{})

	mp.mu.Lock()
	mp.cancel = cancel
	mp.done = done
	mp.snap.QueuedAt = time.Now()
	mp.snap.DepWaitDoneAt = time.Time{}
	mp.snap.LastError = ""
	mp.snap.HasExited = false
	mp.snap.StoppedAt = time.Time{}
	mp.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() {
			mp.mu.Lock()
			mp.cancel = nil
			mp.done = nil
			mp.cmd = nil
			mp.pgid = 0
			mp.mu.Unlock()
			close(done)
		}()

		if waitDeps && len(mp.cfg.DependsOn) > 0 {
			m.setStatus(mp, StatusWaiting, "")
			if err := m.waitForDependencies(ctx, mp.cfg); err != nil {
				if ctx.Err() != nil {
					m.setStatus(mp, StatusStopped, "")
				} else {
					m.emitSystemLog(mp, fmt.Sprintf("dependency wait failed: %v", err))
					m.setStatus(mp, StatusFailed, err.Error())
				}
				return
			}
		}

		mp.mu.Lock()
		mp.snap.DepWaitDoneAt = time.Now()
		mp.mu.Unlock()

		// Pre-flight port conflict warning for TCP/HTTP readiness probes.
		if mp.cfg.Ready != nil && (mp.cfg.Ready.TCP != "" || mp.cfg.Ready.HTTP != "") {
			if port, inUse := metrics.CheckPortConflict(mp.cfg.Ready.TCP, mp.cfg.Ready.HTTP); inUse {
				m.emitSystemLog(mp, fmt.Sprintf("WARNING: port :%d is already in use before starting %s", port, mp.cfg.Name))
			}
		}

		m.runLoop(ctx, mp)
	}()
}

func (m *Manager) waitForDependencies(ctx context.Context, pcfg *config.ProcessConfig) error {
	for {
		allMet := true
		for depName, cond := range pcfg.DependsOn {
			dep := m.procs[depName]
			if dep == nil {
				return fmt.Errorf("missing dependency %q", depName)
			}
			dep.mu.RLock()
			st := dep.snap.Status
			dep.mu.RUnlock()

			if !depConditionMet(st, cond) {
				allMet = false
				break
			}
		}
		if allMet {
			return nil
		}

		ch := m.stateChangedCh()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

func depConditionMet(status ProcessStatus, cond config.DepCondition) bool {
	switch cond {
	case config.DepStarted:
		return status == StatusRunning || status == StatusReady || status == StatusCompleted
	case config.DepHealthy:
		return status == StatusReady
	case config.DepCompleted:
		return status == StatusCompleted
	default:
		return false
	}
}

func (m *Manager) runLoop(ctx context.Context, mp *managedProc) {
	backoff := mp.cfg.Backoff.Duration
	if backoff <= 0 {
		backoff = time.Second
	}

	attempt := 0
	for {
		if ctx.Err() != nil {
			m.setStatus(mp, StatusStopped, "")
			return
		}

		exitCode, runErr := m.runOnce(ctx, mp)

		// Check if stopped intentionally.
		if ctx.Err() != nil {
			mp.mu.Lock()
			mp.snap.StoppedAt = time.Now()
			mp.snap.PID = 0
			mp.mu.Unlock()
			m.setStatus(mp, StatusStopped, "")
			return
		}

		mp.mu.Lock()
		mp.snap.StoppedAt = time.Now()
		mp.snap.PID = 0
		mp.snap.ExitCode = exitCode
		mp.snap.HasExited = true
		mp.mu.Unlock()

		shouldRestart := false
		switch mp.cfg.Restart {
		case config.RestartAlways:
			shouldRestart = true
		case config.RestartOnFailure:
			shouldRestart = exitCode != 0 || runErr != nil
		case config.RestartNo:
			shouldRestart = false
		}

		if shouldRestart && mp.cfg.MaxRestarts > 0 && attempt >= mp.cfg.MaxRestarts {
			m.emitSystemLog(mp, fmt.Sprintf("max restarts (%d) reached; giving up", mp.cfg.MaxRestarts))
			shouldRestart = false
		}

		if !shouldRestart {
			if exitCode == 0 && runErr == nil {
				m.emitSystemLog(mp, "process exited cleanly (code 0)")
				m.setStatus(mp, StatusCompleted, "")
			} else {
				errMsg := fmt.Sprintf("exited with code %d", exitCode)
				if runErr != nil && exitCode == -1 {
					errMsg = runErr.Error()
				}
				m.emitSystemLog(mp, "process failed: "+errMsg)
				m.setStatus(mp, StatusFailed, errMsg)
			}
			return
		}

		attempt++
		mp.mu.Lock()
		mp.snap.Restarts++
		mp.mu.Unlock()

		waitDur := backoff * time.Duration(1<<min(attempt-1, 4))
		if waitDur > 30*time.Second {
			waitDur = 30 * time.Second
		}
		m.emitSystemLog(mp, fmt.Sprintf("exited (code %d); restarting in %s (attempt %d)...", exitCode, waitDur, attempt))
		m.setStatus(mp, StatusStarting, "")

		select {
		case <-ctx.Done():
			m.setStatus(mp, StatusStopped, "")
			return
		case <-time.After(waitDur):
		}
	}
}

func (m *Manager) runOnce(ctx context.Context, mp *managedProc) (int, error) {
	env, err := config.ResolveProcessEnv(m.cfg, mp.cfg)
	if err != nil {
		return -1, err
	}

	shell := m.cfg.Project.Shell
	if len(shell) == 0 {
		shell = []string{"sh", "-c"}
	}
	args := append(append([]string{}, shell[1:]...), mp.cfg.Command)
	cmd := exec.Command(shell[0], args...)
	cmd.Dir = mp.cfg.Dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return -1, err
	}

	m.setStatus(mp, StatusStarting, "")
	if err := cmd.Start(); err != nil {
		return -1, err
	}

	pgid, _ := syscall.Getpgid(cmd.Process.Pid)
	if pgid <= 0 {
		pgid = cmd.Process.Pid
	}

	mp.mu.Lock()
	mp.cmd = cmd
	mp.pgid = pgid
	mp.snap.PID = cmd.Process.Pid
	mp.snap.StartedAt = time.Now()
	mp.snap.ReadyAt = time.Time{}
	mp.mu.Unlock()

	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	// Dedicated channel for log_regex readiness probe.
	var probeLogCh chan LogEntry
	if mp.cfg.Ready != nil && mp.cfg.Ready.LogRegex != "" {
		probeLogCh = make(chan LogEntry, 128)
	}

	var ioWg sync.WaitGroup
	ioWg.Add(2)
	go func() {
		defer ioWg.Done()
		m.streamPipe(mp, "stdout", stdout, probeLogCh)
	}()
	go func() {
		defer ioWg.Done()
		m.streamPipe(mp, "stderr", stderr, probeLogCh)
	}()

	// Readiness probe or immediate ready state.
	if mp.cfg.Ready == nil {
		mp.mu.Lock()
		mp.snap.ReadyAt = time.Now()
		mp.mu.Unlock()
		m.setStatus(mp, StatusReady, "")
	} else {
		m.setStatus(mp, StatusRunning, "")
		go func() {
			if err := WaitReady(runCtx, mp.cfg.Ready, mp.cfg.Dir, env, shell, probeLogCh); err == nil {
				mp.mu.Lock()
				mp.snap.ReadyAt = time.Now()
				mp.mu.Unlock()
				m.setStatus(mp, StatusReady, "")
				m.emitSystemLog(mp, "readiness probe passed")
			} else if runCtx.Err() == nil {
				m.emitSystemLog(mp, fmt.Sprintf("readiness probe warning: %v", err))
			}
		}()
	}

	// Cancel watcher to kill PGID if ctx is canceled while waiting.
	waitDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			m.terminateGroup(pgid, mp.cfg)
		case <-waitDone:
		}
	}()

	ioWg.Wait()
	waitErr := cmd.Wait()
	close(waitDone)
	runCancel()

	if waitErr == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return exitErr.ExitCode(), waitErr
	}
	return -1, waitErr
}

func (m *Manager) streamPipe(mp *managedProc, stream string, r io.Reader, probeLogCh chan<- LogEntry) {
	scanner := bufio.NewScanner(r)
	// Allow up to 1MB single log lines (e.g. large JSON payloads or stack traces).
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		seq := m.seq.Add(1)
		entry := ParseLogLine(mp.cfg.Name, stream, line, seq, time.Now())
		mp.logs.Append(entry)
		m.allLogs.Append(entry)

		if probeLogCh != nil {
			select {
			case probeLogCh <- entry:
			default:
			}
		}

		eCopy := entry
		m.publish(Event{Type: EventLog, Process: mp.cfg.Name, Log: &eCopy})
	}
}

func (m *Manager) emitSystemLog(mp *managedProc, msg string) {
	seq := m.seq.Add(1)
	entry := LogEntry{
		Seq:       seq,
		Timestamp: time.Now(),
		Process:   mp.cfg.Name,
		Stream:    "system",
		Raw:       msg,
		Level:     LevelInfo,
		Message:   msg,
	}
	mp.logs.Append(entry)
	m.allLogs.Append(entry)
	eCopy := entry
	m.publish(Event{Type: EventLog, Process: mp.cfg.Name, Log: &eCopy})
}

func (m *Manager) setStatus(mp *managedProc, status ProcessStatus, lastErr string) {
	mp.mu.Lock()
	mp.snap.Status = status
	if lastErr != "" {
		mp.snap.LastError = lastErr
	}
	snapCopy := mp.snap
	mp.mu.Unlock()

	m.publish(Event{Type: EventStatus, Process: mp.cfg.Name, Snapshot: &snapCopy})
	m.broadcastStateChange()
}

// Snapshots returns all process snapshots sorted by group then DAG/alphabetical order.
func (m *Manager) Snapshots() []ProcessSnapshot {
	out := make([]ProcessSnapshot, 0, len(m.procs))
	for _, mp := range m.procs {
		mp.mu.RLock()
		out = append(out, mp.snap)
		mp.mu.RUnlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Snapshot returns the current snapshot for a single process.
func (m *Manager) Snapshot(name string) (ProcessSnapshot, bool) {
	mp, ok := m.procs[name]
	if !ok {
		return ProcessSnapshot{}, false
	}
	mp.mu.RLock()
	defer mp.mu.RUnlock()
	return mp.snap, true
}

// ProcessLogs returns buffered log entries for a single process.
func (m *Manager) ProcessLogs(name string) []LogEntry {
	mp, ok := m.procs[name]
	if !ok {
		return nil
	}
	return mp.logs.Entries()
}

// AllLogs returns buffered interleaved log entries across all processes.
func (m *Manager) AllLogs() []LogEntry {
	return m.allLogs.Entries()
}

// ClearLogs clears buffered logs for a specific process, or all processes if name == "".
func (m *Manager) ClearLogs(name string) {
	if name == "" {
		m.allLogs.Clear()
		for _, mp := range m.procs {
			mp.logs.Clear()
		}
		return
	}
	if mp, ok := m.procs[name]; ok {
		mp.logs.Clear()
	}
}
