//go:build cgo

package store

// Each session's hook state, kept by the fleet's writer as its events
// commit, so the read of each session's last hook event (LastHooks) is
// answered from memory and not from a query over the events.

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// hookReach is how far back the kept hook state reaches: past the day
// status asks about and the week the view's past does. An ask reaching
// further is read from the rows.
const hookReach = 8 * 24 * time.Hour

// askedNow is how far before the writer's own clock an ask's moment may be
// and still mean now: the asker's clock and the hook's may differ by this
// much, and an event the hook stamped after the asker's now is the agent's
// latest all the same.
const askedNow = 10 * time.Second

// hookPrune is how far the kept state's reach moves before what it no
// longer reaches is dropped.
const hookPrune = time.Hour

// A hookMark is where an event stands in its session's order: by its
// time, then by its id, as the rows order them.
type hookMark struct {
	at time.Time
	id string
}

// after is whether m comes after o.
func (m hookMark) after(o hookMark) bool {
	return m.at.After(o.at) || (m.at.Equal(o.at) && m.id > o.id)
}

// A hookLast is a session's latest event of one kind and what its row's data
// says: why, call, background, turnWhy and refused are read as LastHooks reads them, and
// badWhy and badTurn are why that read fails, nil when it does not.
type hookLast struct {
	mark            hookMark
	agent           string
	why, call       string
	background      int
	turnWhy         string
	refused         *spec.RefusedCall
	badWhy, badTurn error
}

// A hookKind is a session's latest event of one kind, and its latest of that
// kind that names an agent: a tool event with no agent leaves the session's
// agent to the one before it, as LastHooks' query reads it (arg_max skips a
// NULL).
type hookKind struct {
	last, named hookLast
}

// fleetHooks is one fleet's kept hook state: each session's latest events of
// each kind, of every event at or after from.
type fleetHooks struct {
	sessions map[string]map[string]hookKind
	// from is how far back the state holds every event; seeded is whether
	// the rows have been read into it, so it holds every event from then on.
	from   time.Time
	seeded bool
	// newest is the latest time of any event the state was given.
	newest time.Time
}

// hookState is the hook state of each fleet the writer writes events for.
// Each event only moves its session's latest of its kind forward, so the
// same events, given in any order and any number of times, end in the same
// state: a hook's event sent again, or one taken in late from the unsent
// files, changes nothing it should not.
type hookState struct {
	mu     sync.Mutex
	fleets map[string]*fleetHooks
}

// fleet is project's state, made empty when it has none. h.mu is held.
func (h *hookState) fleet(project string) *fleetHooks {
	if h.fleets == nil {
		h.fleets = map[string]*fleetHooks{}
	}
	f := h.fleets[project]
	if f == nil {
		f = &fleetHooks{sessions: map[string]map[string]hookKind{}}
		h.fleets[project] = f
	}
	return f
}

// given takes in e, an event whose row has committed. Only the runtime's own
// events of a session are kept, as LastHooks reads only those.
func (h *hookState) given(e spec.SpoolEvent) {
	if e.Src != sourceHook || e.Session == "" || e.Project == "" {
		return
	}
	if e.Kind == spec.SpoolSessionStart && e.Data["source"] == spec.SourceCompact {
		return // notCompaction
	}
	last := hookLast{mark: hookMark{at: rowTime(e.TS), id: e.ID}, agent: e.Agent}
	if data := hookData(e.Data); data != "" {
		last.why, last.call, last.badWhy = readWhy(data)
		last.background, last.turnWhy, last.refused, last.badTurn = readTurn(data)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.fleet(e.Project)
	f.keep(e.Session, e.Kind, last, false)
	if last.agent != "" {
		f.keep(e.Session, e.Kind, last, true)
	}
}

// keep makes last session's latest event of kind, or with named its latest
// that names an agent, when it comes after the one held, or none is.
func (f *fleetHooks) keep(session, kind string, last hookLast, named bool) {
	if f.seeded && last.mark.at.Before(f.from) {
		return
	}
	if last.mark.at.After(f.newest) {
		f.newest = last.mark.at
	}
	kinds := f.sessions[session]
	if kinds == nil {
		kinds = map[string]hookKind{}
		f.sessions[session] = kinds
	}
	k := kinds[kind]
	held := &k.last
	if named {
		held = &k.named
	}
	if held.mark.id == "" || last.mark.after(held.mark) {
		*held = last
	}
	kinds[kind] = k
}

// prune drops what is older than from, which the state then reaches back to.
func (f *fleetHooks) prune(from time.Time) {
	for s, kinds := range f.sessions {
		for k, held := range kinds {
			if held.named.mark.at.Before(from) {
				held.named = hookLast{}
				kinds[k] = held
			}
			if held.last.mark.at.Before(from) {
				delete(kinds, k)
			}
		}
		if len(kinds) == 0 {
			delete(f.sessions, s)
		}
	}
	f.from = from
}

// keptHooks is LastHooks' answer from the kept state, and whether it could
// give one: q must reach no further back than the state does, and no event
// the state was given may come after q.To, as a row read up to q.To would
// leave it out. The rows are read into the state on a fleet's first ask.
func (w *Writer) keptHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, bool, error) {
	now := time.Now()
	if err := w.seedHooks(ctx, q.Project, now); err != nil {
		return nil, false, err
	}
	h := &w.hooks
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.fleet(q.Project)
	if from := rowTime(now.Add(-hookReach)); from.Sub(f.from) > hookPrune {
		f.prune(from)
	}
	from, to := rowTime(q.From), rowTime(q.To)
	if from.Before(f.from) || (to.Before(f.newest) && now.Sub(to) > askedNow) {
		return nil, false, nil
	}
	got, err := f.answer(q, from)
	return got, true, err
}

// seedHooks reads project's rows into its kept state, once: each session's
// latest event of each kind from hookReach before now on. An event that
// commits while they are read is given to the state as well, and the state
// keeps the later of the two, so none is lost.
func (w *Writer) seedHooks(ctx context.Context, project string, now time.Time) (err error) {
	h := &w.hooks
	h.mu.Lock()
	seeded := h.fleet(project).seeded
	h.mu.Unlock()
	if seeded {
		return nil
	}
	from := rowTime(now.Add(-hookReach))
	w.kinds.eventReads.Add(1)
	// The rows are picked by their keys, then read: a window over the wide
	// columns holds every row of the reach to pick them.
	rows, err := w.s.db.QueryContext(ctx, `WITH picked AS (
			SELECT arg_max(rowid, ("at", id)) AS latest, arg_max(rowid, ("at", id)) FILTER (agent IS NOT NULL) AS named
			FROM events WHERE project = ? AND src = 'hook' AND session_id <> '' AND "at" >= ? AND `+notCompaction+`
			GROUP BY session_id, kind),
		named AS (SELECT named AS id FROM picked WHERE named IS NOT NULL)
		SELECT session_id, kind, id, "at", agent, fields::VARCHAR, rowid IN (SELECT id FROM named) FROM events
		WHERE rowid IN (SELECT latest FROM picked UNION SELECT id FROM named)`, project, from)
	if err != nil {
		return fmt.Errorf("read %s's hook events: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	type seed struct {
		session, kind string
		last          hookLast
		named         bool
	}
	var seeds []seed
	for rows.Next() {
		var s seed
		var agent, fields sql.NullString
		if err := rows.Scan(&s.session, &s.kind, &s.last.mark.id, &s.last.mark.at, &agent, &fields, &s.named); err != nil {
			return fmt.Errorf("read %s's hook events: %w", project, err)
		}
		s.last.mark.at, s.last.agent = rowTime(s.last.mark.at), agent.String
		if fields.Valid {
			s.last.why, s.last.call, s.last.badWhy = readWhy(fields.String)
			s.last.background, s.last.turnWhy, s.last.refused, s.last.badTurn = readTurn(fields.String)
		}
		seeds = append(seeds, s)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read %s's hook events: %w", project, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.fleet(project)
	if f.seeded {
		return nil
	}
	for _, s := range seeds {
		f.keep(s.session, s.kind, s.last, false)
		if s.named {
			f.keep(s.session, s.kind, s.last, true)
		}
	}
	f.prune(from)
	f.seeded = true
	return nil
}

// answer is q's rows from the state, as LastHooks' query reads them from the
// events from from to q.To, every event the state holds being by q.To, by
// session.
func (f *fleetHooks) answer(q spec.LastHooksAsk, from time.Time) ([]spec.LastHook, error) {
	sessions := make([]string, 0, len(f.sessions))
	for s := range f.sessions {
		if len(q.Sessions) == 0 || slices.Contains(q.Sessions, s) {
			sessions = append(sessions, s)
		}
	}
	slices.Sort(sessions)
	var out []spec.LastHook
	for _, s := range sessions {
		r, ok, err := keptRow(s, f.sessions[s], q, from)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// keptRow is session's row of q from its kinds: its latest event of
// q.Kinds, when its latest of q.After came and whether after that one, and
// its latest of q.Turns; its agent the first's, else that of its latest of
// q.After that names one. A session with no event of q.Kinds or q.After has
// none.
func keptRow(session string, kinds map[string]hookKind, q spec.LastHooksAsk, from time.Time) (spec.LastHook, bool, error) {
	r := spec.LastHook{Session: session}
	l, hasL := latestOf(kinds, q.Kinds, from, false)
	t, hasT := latestOf(kinds, q.After, from, false)
	if !hasL && !hasT {
		return r, false, nil
	}
	if named, ok := latestOf(kinds, q.After, from, true); ok {
		r.Agent = named.agent
	}
	if hasT {
		r.Tool = t.mark.at
	}
	if hasL {
		if l.badWhy != nil {
			return r, false, fmt.Errorf("the data of %s's last %s: %w", session, l.kind, l.badWhy)
		}
		r.Kind, r.At, r.Why, r.Call = l.kind, l.mark.at, l.why, l.call
		r.After = hasT && t.mark.after(l.mark)
		r.Agent = cmp.Or(l.agent, r.Agent)
	}
	if u, ok := latestOf(kinds, q.Turns, from, false); ok {
		if u.badTurn != nil {
			return r, false, fmt.Errorf("the data of %s's last %s: %w", session, u.kind, u.badTurn)
		}
		r.Turn, r.TurnAt, r.TurnWhy, r.Background, r.Refused = u.kind, u.mark.at, u.turnWhy, u.background, u.refused
	}
	return r, true, nil
}

// aKind is a hookLast and the kind it is the latest of.
type aKind struct {
	hookLast
	kind string
}

// latestOf is the latest of kinds' events at or after from, of those that
// name an agent where named, and whether there is one.
func latestOf(held map[string]hookKind, kinds []string, from time.Time, named bool) (aKind, bool) {
	var out aKind
	found := false
	for _, k := range kinds {
		h, ok := held[k]
		last := h.last
		if named {
			last = h.named
		}
		if !ok || last.mark.id == "" || last.mark.at.Before(from) || (found && !last.mark.after(out.mark)) {
			continue
		}
		out, found = aKind{hookLast: last, kind: k}, true
	}
	return out, found
}

// hookData is the part of data LastHooks reads, as JSON, "" where data holds
// none of it.
func hookData(data map[string]any) string {
	part := map[string]any{}
	for _, k := range []string{"why", "call", "background_tasks", "refused"} {
		if v, ok := data[k]; ok {
			part[k] = v
		}
	}
	if len(part) == 0 {
		return ""
	}
	b, err := json.Marshal(part)
	if err != nil {
		return "" // the event's row would have been refused: none is given
	}
	return string(b)
}

// readWhy is an event's why and call as LastHooks reads them from its data.
func readWhy(fields string) (why, call string, err error) {
	var data struct {
		Why  string `json:"why"`
		Call string `json:"call"`
	}
	err = json.Unmarshal([]byte(fields), &data)
	return data.Why, data.Call, err
}

// readTurn is a turn's event's background tasks, why and refused call as
// LastHooks reads them from its data.
func readTurn(fields string) (background int, why string, refused *spec.RefusedCall, err error) {
	var data struct {
		Background int               `json:"background_tasks"`
		Why        string            `json:"why"`
		Refused    *spec.RefusedCall `json:"refused"`
	}
	err = json.Unmarshal([]byte(fields), &data)
	return data.Background, data.Why, data.Refused, err
}

// rowTime is t as a row holds it: in UTC, to the microsecond.
func rowTime(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

// keepingHooks is wr, the write of e, giving e to the hook state once its
// row is written, in its transaction: a caller that stops waiting leaves its
// write to commit, so the state can't wait for the caller's answer. A write
// made again after its transaction rolled back gives e again, which changes
// nothing; a transaction that then fails to commit leaves e kept, and the
// hook, told its event was not written, keeps it unsent and sends it again.
func (w *Writer) keepingHooks(wr write, e spec.SpoolEvent) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		if err := wr(ctx, tx); err != nil {
			return err
		}
		w.hooks.given(e)
		w.kinds.given(e)
		return nil
	}
}
