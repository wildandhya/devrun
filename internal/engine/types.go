package engine

import "time"

// ProcessStatus represents the lifecycle state of a managed process.
type ProcessStatus string

const (
	StatusPending   ProcessStatus = "pending"
	StatusWaiting   ProcessStatus = "waiting"
	StatusStarting  ProcessStatus = "starting"
	StatusRunning   ProcessStatus = "running"
	StatusReady     ProcessStatus = "ready"
	StatusStopping  ProcessStatus = "stopping"
	StatusStopped   ProcessStatus = "stopped"
	StatusCompleted ProcessStatus = "completed"
	StatusFailed    ProcessStatus = "failed"
	StatusDisabled  ProcessStatus = "disabled"
)

// IsTerminal reports whether the status is an inactive/ended state.
func (s ProcessStatus) IsTerminal() bool {
	return s == StatusStopped || s == StatusCompleted || s == StatusFailed || s == StatusDisabled
}

// LogLevel is the normalized severity of a log line.
type LogLevel int

const (
	LevelUnknown LogLevel = iota
	LevelDebug
	LevelInfo
	LevelWarn
	LevelError
)

func (l LogLevel) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return ""
	}
}

// ParseLogLevel parses a level string (debug, info, warn, error).
func ParseLogLevel(s string) LogLevel {
	switch s {
	case "debug", "DEBUG", "dbg", "DBG":
		return LevelDebug
	case "info", "INFO", "inf", "INF":
		return LevelInfo
	case "warn", "WARN", "warning", "WRN":
		return LevelWarn
	case "error", "ERROR", "err", "ERR":
		return LevelError
	default:
		return LevelUnknown
	}
}

// LogEntry represents a single captured log line from a process or the orchestrator.
type LogEntry struct {
	Seq       uint64     `json:"seq"`
	Timestamp time.Time  `json:"timestamp"`
	Process   string     `json:"process"`
	Stream    string     `json:"stream"` // "stdout", "stderr", "system"
	Raw       string     `json:"raw"`
	IsJSON    bool       `json:"is_json"`
	Level     LogLevel   `json:"level"`
	Message   string     `json:"message"`
	Fields    []LogField `json:"fields,omitempty"`
}

// LogField is a sorted key-value pair extracted from a structured JSON log line.
type LogField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ProcessSnapshot is a read-only point-in-time summary of a process.
type ProcessSnapshot struct {
	Name          string        `json:"name"`
	Group         string        `json:"group"`
	Description   string        `json:"description,omitempty"`
	Status        ProcessStatus `json:"status"`
	PID           int           `json:"pid"`
	ExitCode      int           `json:"exit_code"`
	HasExited     bool          `json:"has_exited"`
	Restarts      int           `json:"restarts"`
	QueuedAt      time.Time     `json:"queued_at,omitempty"`
	DepWaitDoneAt time.Time     `json:"dep_wait_done_at,omitempty"`
	StartedAt     time.Time     `json:"started_at,omitempty"`
	ReadyAt       time.Time     `json:"ready_at,omitempty"`
	StoppedAt     time.Time     `json:"stopped_at,omitempty"`
	LastError     string        `json:"last_error,omitempty"`
	Ports         []int         `json:"ports,omitempty"`
	CPUPercent    float64       `json:"cpu_percent"`
	MemBytes      uint64        `json:"mem_bytes"`
	CPUHistory    []float64     `json:"cpu_history,omitempty"`
	MemHistory    []uint64      `json:"mem_history,omitempty"`
}

// TimelineEntry represents a single row in the startup waterfall timeline.
type TimelineEntry struct {
	Name      string        `json:"name"`
	Group     string        `json:"group"`
	Status    ProcessStatus `json:"status"`
	OffsetMs  int64         `json:"offset_ms"`  // ms since StartAll
	WaitMs    int64         `json:"wait_ms"`    // ms waiting for dependencies
	StartupMs int64         `json:"startup_ms"` // ms from spawn to ready/completed
	TotalMs   int64         `json:"total_ms"`   // WaitMs + StartupMs
}

// Uptime returns the running duration for active processes, or 0 if inactive.
func (p ProcessSnapshot) Uptime() time.Duration {
	if p.StartedAt.IsZero() {
		return 0
	}
	if p.Status == StatusRunning || p.Status == StatusReady || p.Status == StatusStarting {
		return time.Since(p.StartedAt)
	}
	if !p.StoppedAt.IsZero() {
		return p.StoppedAt.Sub(p.StartedAt)
	}
	return 0
}

// EventType identifies the kind of engine event.
type EventType int

const (
	EventLog EventType = iota
	EventStatus
	EventShutdown
)

// Event is emitted on the Manager's pub/sub bus.
type Event struct {
	Type     EventType        `json:"type"`
	Process  string           `json:"process,omitempty"`
	Log      *LogEntry        `json:"log,omitempty"`
	Snapshot *ProcessSnapshot `json:"snapshot,omitempty"`
}
