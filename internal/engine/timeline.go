package engine

import "time"

// Timeline computes the startup waterfall breakdown for all processes in DAG order.
func (m *Manager) Timeline() []TimelineEntry {
	origin := m.StartedAt()
	if origin.IsZero() {
		origin = time.Now()
	}
	now := time.Now()

	entries := make([]TimelineEntry, 0, len(m.dag.Order))
	for _, name := range m.dag.Order {
		mp := m.procs[name]
		mp.mu.RLock()
		s := mp.snap
		mp.mu.RUnlock()

		entry := TimelineEntry{
			Name:   s.Name,
			Group:  s.Group,
			Status: s.Status,
		}

		if !s.QueuedAt.IsZero() {
			entry.OffsetMs = max(s.QueuedAt.Sub(origin).Milliseconds(), 0)
			waitEnd := s.DepWaitDoneAt
			if waitEnd.IsZero() {
				if !s.StartedAt.IsZero() {
					waitEnd = s.StartedAt
				} else if s.Status == StatusWaiting {
					waitEnd = now
				}
			}
			if !waitEnd.IsZero() {
				entry.WaitMs = max(waitEnd.Sub(s.QueuedAt).Milliseconds(), 0)
			}
		}

		if !s.StartedAt.IsZero() {
			readyEnd := s.ReadyAt
			if readyEnd.IsZero() {
				if s.Status == StatusCompleted || s.Status == StatusFailed || s.Status == StatusStopped {
					readyEnd = s.StoppedAt
				} else {
					readyEnd = now
				}
			}
			if !readyEnd.IsZero() {
				entry.StartupMs = max(readyEnd.Sub(s.StartedAt).Milliseconds(), 0)
			}
		}

		entry.TotalMs = entry.WaitMs + entry.StartupMs
		entries = append(entries, entry)
	}
	return entries
}
