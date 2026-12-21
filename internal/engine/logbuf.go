package engine

import "sync"

// LogBuffer is a thread-safe fixed-capacity ring buffer for LogEntry items.
type LogBuffer struct {
	mu      sync.RWMutex
	entries []LogEntry
	cap     int
	head    int
	count   int
}

// NewLogBuffer creates a ring buffer holding up to capacity lines.
func NewLogBuffer(capacity int) *LogBuffer {
	if capacity <= 0 {
		capacity = 5000
	}
	return &LogBuffer{
		entries: make([]LogEntry, capacity),
		cap:     capacity,
	}
}

// Append adds an entry, overwriting the oldest entry when full.
func (b *LogBuffer) Append(e LogEntry) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.count < b.cap {
		idx := (b.head + b.count) % b.cap
		b.entries[idx] = e
		b.count++
	} else {
		b.entries[b.head] = e
		b.head = (b.head + 1) % b.cap
	}
}

// Entries returns a chronological copy of all buffered entries.
func (b *LogBuffer) Entries() []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.count == 0 {
		return nil
	}
	out := make([]LogEntry, b.count)
	for i := 0; i < b.count; i++ {
		out[i] = b.entries[(b.head+i)%b.cap]
	}
	return out
}

// Tail returns up to the last n entries in chronological order.
func (b *LogBuffer) Tail(n int) []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.count == 0 || n <= 0 {
		return nil
	}
	if n > b.count {
		n = b.count
	}
	start := b.count - n
	out := make([]LogEntry, n)
	for i := 0; i < n; i++ {
		out[i] = b.entries[(b.head+start+i)%b.cap]
	}
	return out
}

// Clear empties the buffer.
func (b *LogBuffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.head = 0
	b.count = 0
}

// Len returns the current number of stored entries.
func (b *LogBuffer) Len() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.count
}
