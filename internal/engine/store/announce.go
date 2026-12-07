//go:build cgo

package store

import "slices"

// The tables whose writes a Writer announces: what the Engine's stream of
// commits tells its readers moved.
const (
	agentStateTable = "agent_state"
	eventsTable     = "events"
)

// Announce has tell told, after each commit, the tables its writes that
// committed moved, each once, in the order first written; a commit that
// moved none tells nothing. It is told on the writer's goroutine before the
// writes' callers are answered, so it must not wait: a caller told its
// write committed knows its table was announced. A later Announce replaces
// tell; nil stops it.
func (w *Writer) Announce(tell func(tables []string)) {
	if tell == nil {
		w.announce.Store(nil)
		return
	}
	w.announce.Store(&tell)
}

// moved tells Announce's func the tables batch's writes moved that
// committed, by errs.
func (w *Writer) moved(batch []job, errs []error) {
	tell := w.announce.Load()
	if tell == nil {
		return
	}
	var tables []string
	for i, j := range batch {
		if j.table != "" && errs[i] == nil && !slices.Contains(tables, j.table) {
			tables = append(tables, j.table)
		}
	}
	if len(tables) > 0 {
		(*tell)(tables)
	}
}
