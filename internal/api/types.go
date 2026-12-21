package api

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"
)

// InfoResponse describes the running devrun orchestrator instance.
type InfoResponse struct {
	Project    string    `json:"project"`
	ConfigPath string    `json:"config_path"`
	PID        int       `json:"pid"`
	StartedAt  time.Time `json:"started_at"`
	Version    string    `json:"version"`
}

// LogsQuery configures log filtering when fetching from the Control API.
type LogsQuery struct {
	Process string
	Tail    int
	Level   string
	Grep    string
}

// SocketPathForConfig returns a deterministic Unix domain socket path for a config file.
func SocketPathForConfig(configPath string) string {
	abs, err := filepath.Abs(configPath)
	if err != nil {
		abs = configPath
	}
	sum := sha256.Sum256([]byte(abs))
	short := hex.EncodeToString(sum[:6])
	return filepath.Join(os.TempDir(), "devrun-"+short+".sock")
}
