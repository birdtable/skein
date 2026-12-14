package watch

import (
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ByAgent is a fleet's window of events split by agent, kept between the
// rounds of the Engine's worker so each round splits only the rows past the
// last one it split: Assess then reads an agent's own events, where it read
// every agent's, once for each agent, every round. A window that does not
// hold the last row split, or whose rows the split no longer matches (a row
// landed behind the last one, one deleted), is split again whole.
type ByAgent struct {
	mu     sync.Mutex
	lastID string
	lastTS time.Time
	by     map[string][]spec.SpoolEvent
}

// Of is events, a window oldest first as the store orders it, by agent,
// each agent's in the window's order and cut to its length, so a reader's
// append never reaches the rows kept.
func (s *ByAgent) Of(events []spec.SpoolEvent) map[string][]spec.SpoolEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := s.past(events)
	if start < 0 || !s.trim(events, start) {
		s.by, start = map[string][]spec.SpoolEvent{}, 0
	}
	for _, e := range events[start:] {
		s.by[e.Agent] = append(s.by[e.Agent], e)
	}
	if n := len(events); n > 0 {
		s.lastID, s.lastTS = events[n-1].ID, events[n-1].TS
	}
	out := make(map[string][]spec.SpoolEvent, len(s.by))
	for agent, rows := range s.by {
		out[agent] = slices.Clip(rows)
	}
	return out
}

// past is the index in events just after the last row split, -1 where
// events does not hold it. The rows past it are the newest, so it is
// looked for from the end.
func (s *ByAgent) past(events []spec.SpoolEvent) int {
	if s.by == nil || s.lastID == "" {
		return -1
	}
	for i, e := range slices.Backward(events) {
		if e.ID == s.lastID && e.TS.Equal(s.lastTS) {
			return i + 1
		}
	}
	return -1
}

// trim drops each agent's rows that fell out of the window, those before
// its first row, and is whether the rows kept are the window's up to start.
func (s *ByAgent) trim(events []spec.SpoolEvent, start int) bool {
	if start == 0 {
		return false
	}
	first, held := events[0], 0
	for agent, rows := range s.by {
		i := 0
		for i < len(rows) && before(rows[i], first) {
			i++
		}
		if i == len(rows) {
			delete(s.by, agent)
			continue
		}
		s.by[agent] = rows[i:]
		held += len(rows) - i
	}
	return held == start
}

// before is whether row a comes before row b in the store's order: by
// time, then by id.
func before(a, b spec.SpoolEvent) bool {
	return a.TS.Before(b.TS) || a.TS.Equal(b.TS) && a.ID < b.ID
}
