package metrics

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

const historySize = 30

// Sample holds point-in-time resource metrics and sparkline history for a process tree.
type Sample struct {
	CPUPercent float64
	MemBytes   uint64
	Ports      []int
	CPUHistory []float64
	MemHistory []uint64
}

// TargetProvider supplies the active (processName -> rootPID) mapping to sample.
type TargetProvider func() map[string]int

// Sink receives updated metrics for a process.
type Sink func(name string, s Sample)

// Collector periodically samples CPU%, RSS memory, and active listening TCP ports
// for every managed process and its child tree.
type Collector struct {
	interval time.Duration
	provider TargetProvider
	sink     Sink

	mu      sync.Mutex
	cpuHist map[string][]float64
	memHist map[string][]uint64
}

// NewCollector creates a metrics collector polling at interval (default 1s).
func NewCollector(interval time.Duration, provider TargetProvider, sink Sink) *Collector {
	if interval <= 0 {
		interval = time.Second
	}
	return &Collector{
		interval: interval,
		provider: provider,
		sink:     sink,
		cpuHist:  make(map[string][]float64),
		memHist:  make(map[string][]uint64),
	}
}

// Run polls until ctx is canceled.
func (c *Collector) Run(ctx context.Context) {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	c.pollOnce()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.pollOnce()
		}
	}
}

func (c *Collector) pollOnce() {
	targets := c.provider()
	if len(targets) == 0 {
		return
	}

	// Build a single snapshot of listening TCP ports keyed by PID (fast, one syscall).
	portsByPID := listeningPortsByPID()

	for name, rootPID := range targets {
		if rootPID <= 0 {
			c.sink(name, Sample{})
			continue
		}

		pids := collectProcessTree(int32(rootPID))
		var totalCPU float64
		var totalMem uint64
		portSet := make(map[int]struct{})

		for _, pid := range pids {
			p, err := process.NewProcess(pid)
			if err != nil {
				continue
			}
			if cpu, err := p.CPUPercent(); err == nil && !math.IsNaN(cpu) {
				totalCPU += cpu
			}
			if mem, err := p.MemoryInfo(); err == nil && mem != nil {
				totalMem += mem.RSS
			}
			for _, port := range portsByPID[pid] {
				portSet[port] = struct{}{}
			}
		}

		ports := make([]int, 0, len(portSet))
		for p := range portSet {
			ports = append(ports, p)
		}
		sort.Ints(ports)

		c.mu.Lock()
		c.cpuHist[name] = appendRingFloat(c.cpuHist[name], totalCPU, historySize)
		c.memHist[name] = appendRingUint64(c.memHist[name], totalMem, historySize)
		cpuCopy := append([]float64(nil), c.cpuHist[name]...)
		memCopy := append([]uint64(nil), c.memHist[name]...)
		c.mu.Unlock()

		c.sink(name, Sample{
			CPUPercent: totalCPU,
			MemBytes:   totalMem,
			Ports:      ports,
			CPUHistory: cpuCopy,
			MemHistory: memCopy,
		})
	}
}

func collectProcessTree(root int32) []int32 {
	seen := map[int32]bool{root: true}
	queue := []int32{root}
	res := []int32{root}

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		p, err := process.NewProcess(curr)
		if err != nil {
			continue
		}
		children, err := p.Children()
		if err != nil {
			continue
		}
		for _, ch := range children {
			if !seen[ch.Pid] {
				seen[ch.Pid] = true
				queue = append(queue, ch.Pid)
				res = append(res, ch.Pid)
			}
		}
	}
	return res
}

func listeningPortsByPID() map[int32][]int {
	res := make(map[int32][]int)
	conns, err := gnet.Connections("tcp")
	if err != nil {
		return res
	}
	for _, conn := range conns {
		if conn.Status == "LISTEN" && conn.Pid > 0 && conn.Laddr.Port > 0 {
			res[conn.Pid] = append(res[conn.Pid], int(conn.Laddr.Port))
		}
	}
	return res
}

func appendRingFloat(s []float64, v float64, maxLen int) []float64 {
	s = append(s, v)
	if len(s) > maxLen {
		s = s[len(s)-maxLen:]
	}
	return s
}

func appendRingUint64(s []uint64, v uint64, maxLen int) []uint64 {
	s = append(s, v)
	if len(s) > maxLen {
		s = s[len(s)-maxLen:]
	}
	return s
}

var sparkBlocks = []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// Sparkline renders a slice of float64 values as a compact Unicode bar chart.
func Sparkline(values []float64, width int) string {
	if len(values) == 0 || width <= 0 {
		return ""
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	maxVal := 0.0
	for _, v := range values {
		if v > maxVal {
			maxVal = v
		}
	}
	if maxVal <= 0 {
		return strings.Repeat(string(sparkBlocks[0]), len(values))
	}

	var b strings.Builder
	for _, v := range values {
		idx := int(math.Round((v / maxVal) * float64(len(sparkBlocks)-1)))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sparkBlocks) {
			idx = len(sparkBlocks) - 1
		}
		b.WriteRune(sparkBlocks[idx])
	}
	return b.String()
}

// FormatBytes formats a byte count into a human-readable string (e.g., 42.1 MB).
func FormatBytes(b uint64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.1fGB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1fMB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.0fKB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%dB", b)
	}
}

// CheckPortConflict checks if a TCP host:port (or HTTP URL's port) is already accepting connections.
func CheckPortConflict(tcpAddr, httpURL string) (int, bool) {
	addr := tcpAddr
	if addr == "" && httpURL != "" {
		if u, err := url.Parse(httpURL); err == nil && u.Host != "" {
			addr = u.Host
			if !strings.Contains(addr, ":") {
				if u.Scheme == "https" {
					addr += ":443"
				} else {
					addr += ":80"
				}
			}
		}
	}
	if addr == "" {
		return 0, false
	}

	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		return 0, false
	}

	conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
	if err != nil {
		return port, false
	}
	conn.Close()
	return port, true
}
