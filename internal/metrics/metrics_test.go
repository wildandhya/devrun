package metrics

import (
	"net"
	"os"
	"testing"
)

func TestSparklineAndFormatBytes(t *testing.T) {
	s := Sparkline([]float64{0, 25, 50, 75, 100}, 10)
	if len([]rune(s)) != 5 {
		t.Fatalf("expected 5 runes, got %q", s)
	}
	if got := FormatBytes(42 * 1024 * 1024); got != "42.0MB" {
		t.Errorf("expected 42.0MB, got %q", got)
	}
}

func TestCheckPortConflictAndListeningPorts(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	addr := ln.Addr().String()
	port, conflict := CheckPortConflict(addr, "")
	if !conflict || port <= 0 {
		t.Fatalf("expected port conflict on %s, got port=%d conflict=%v", addr, port, conflict)
	}

	// Verify our own PID's listening ports include this port (best-effort on macOS/Linux).
	byPID := listeningPortsByPID()
	myPorts := byPID[int32(os.Getpid())]
	found := false
	for _, p := range myPorts {
		if p == port {
			found = true
			break
		}
	}
	if len(byPID) > 0 && !found {
		t.Logf("listeningPortsByPID returned %d pids; current pid %d ports=%v (expected %d)", len(byPID), os.Getpid(), myPorts, port)
	}
}
