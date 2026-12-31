package main

// What a round asks with a time that moves: the ledger past its last line, the
// events past the last one read, each session's last hook event over the last
// day and the job runs of the last minutes. The words of the ask are never the
// same twice, so what is held is the rows and the span they were read over,
// and an ask inside that span is cut from them. An ask that reaches further
// back is read again, and held in their place. They are dropped as kept.go's
// lists are.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// heldMost is how many events or job runs, and heldLedger how much of the
	// ledger, one held answer is at most: a command's read of a month is not
	// kept in memory for a round that reads an hour.
	heldMost   = 2000
	heldLedger = 64 << 10
	// hooksBack is how far back an ask of the last hook events may reach and
	// be held, inside what skein-database answers from its own memory.
	hooksBack = 7 * 24 * time.Hour
)

// ahead is past any event's time: events are read up to it and cut to the ask,
// so one dated after the ask's To is not taken for none.
//
//nolint:gochecknoglobals // a moment, read only
var ahead = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// tailRead is a machine's ledger lines past the seq after.
type tailRead struct {
	after uint64
	lines []byte
}

// past is the lines of r past seq after, and whether r holds them all: it was
// read from no later a seq, and each of its lines says its own.
func (r tailRead) past(after uint64) ([]byte, bool) {
	if after < r.after {
		return nil, false
	}
	rest := r.lines
	for len(rest) > 0 {
		line, next, _ := bytes.Cut(rest, []byte("\n"))
		var at struct {
			Seq uint64 `json:"seq"`
		}
		if err := json.Unmarshal(line, &at); err != nil || at.Seq == 0 {
			return nil, false
		}
		if at.Seq > after {
			break // the lines are in their seqs' order
		}
		rest = next
	}
	return rest, true
}

// LedgerAfter is the client's, the end of a machine's chain as held. The whole
// chain is not held, nor every machine's.
func (f *fleetDatabase) LedgerAfter(ctx context.Context, machine string, after uint64, w io.Writer) error {
	if after == 0 || machine == "" {
		return f.Client.LedgerAfter(ctx, machine, after, w)
	}
	held, ok, drops := f.kept.ledger.held(machine)
	if ok {
		if lines, whole := held[0].past(after); whole {
			_, err := w.Write(lines)
			return err
		}
	}
	var read chunk
	if err := f.Client.LedgerAfter(ctx, machine, after, &read); err != nil {
		return err
	}
	if len(read) <= heldLedger {
		f.kept.ledger.hold(machine, []tailRead{{after: after, lines: read}}, drops)
	}
	_, err := w.Write(read)
	return err
}

// chunk is what was written to it.
type chunk []byte

func (c *chunk) Write(b []byte) (int, error) {
	*c = append(*c, b...)
	return len(b), nil
}

// hooksRead is each session's last hook event from from on, whenever stamped.
type hooksRead struct {
	from time.Time
	rows []spec.LastHook
}

// any is whether a time of r's rows is one is says so of.
func (r hooksRead) any(is func(time.Time) bool) bool {
	return slices.ContainsFunc(r.rows, func(h spec.LastHook) bool {
		return slices.ContainsFunc([]time.Time{h.At, h.Tool, h.TurnAt}, func(t time.Time) bool { return !t.IsZero() && is(t) })
	})
}

// reaches is whether r is what a read from from on is answered while no event
// comes: one that starts no earlier, with no event of r's before it. A
// session's agent may be from an event before it.
func (r hooksRead) reaches(from time.Time) bool {
	return !from.Before(r.from) && !r.any(func(t time.Time) bool { return t.Before(from) })
}

// LastHooks is the client's, as held. An event may be stamped after the ask's
// To, by a clock a little ahead: it is held with the rest, so a later round
// sees it, and an ask that ends before it, which it hides an earlier event
// from, is asked as it is. What a row's Refused points to is held too, so it
// is read and never changed.
func (f *fleetDatabase) LastHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error) {
	if time.Since(q.From) > hooksBack {
		return f.Client.LastHooks(ctx, q)
	}
	key := fmt.Sprintf("%q", [][]string{{q.Project}, q.Sessions, q.Kinds, q.After, q.Turns})
	held, ok, drops := f.kept.hooks.held(key)
	if !ok || !held[0].reaches(q.From) {
		all := q
		all.To = ahead
		rows, err := f.Client.LastHooks(ctx, all)
		if err != nil {
			return nil, err
		}
		held = []hooksRead{{from: q.From, rows: rows}}
		f.kept.hooks.hold(key, held, drops)
	}
	if held[0].any(func(t time.Time) bool { return t.After(q.To) }) {
		return f.Client.LastHooks(ctx, q)
	}
	return slices.Clone(held[0].rows), nil
}

// startOf is the place in the events' order that a read from from, past after
// where it is set, starts after.
func startOf(from time.Time, after *spec.EventCursor) spec.EventCursor {
	if after != nil && !after.At.Before(from) {
		return *after
	}
	return spec.EventCursor{At: from.Truncate(time.Microsecond)} // the store's precision; before every id
}

// ended is whether no event of kind is past start, as held, and the drops so
// far.
func (f *fleetDatabase) ended(project, kind string, start spec.EventCursor) (none bool, drops uint64) {
	end, ok, drops := f.kept.ends.held(project + "\x00" + kind)
	return ok && (start.At.After(end[0].At) || start.At.Equal(end[0].At) && start.ID >= end[0].ID), drops
}

// EventPage is the client's. Where the events of a kind end is held, so an ask
// past the last one is answered with none.
func (f *fleetDatabase) EventPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
	start := startOf(from, after)
	none, drops := f.ended(project, kind, start)
	if none {
		return nil, false, nil
	}
	rows, more, err := f.Client.EventPage(ctx, project, kind, from, ahead, after)
	if err != nil {
		return nil, false, err
	}
	if !more {
		if n := len(rows); n > 0 {
			start = spec.EventCursor{At: rows[n-1].TS, ID: rows[n-1].ID}
		}
		f.kept.ends.hold(project+"\x00"+kind, []spec.EventCursor{start}, drops)
	}
	upTo := within(rows, from, to)
	return upTo, more && len(upTo) == len(rows), nil
}

// EventsHeld is the client's, as held for the same from and cursor: the rows up
// to a cursor are the same whatever later moment the ask runs to.
func (f *fleetDatabase) EventsHeld(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (int, error) {
	if after.At.After(to) {
		return f.Client.EventsHeld(ctx, project, kind, from, to, after)
	}
	key := fmt.Sprintf("%q %d %d %q", []string{project, kind}, from.UnixMicro(), after.At.UnixMicro(), after.ID)
	n, err := f.kept.counts.read(key, func() ([]int, error) {
		n, err := f.Client.EventsHeld(ctx, project, kind, from, to, after)
		return []int{n}, err
	})
	if err != nil {
		return 0, err
	}
	return n[0], nil
}

// eventsRead is the events of a kind from from on.
type eventsRead struct {
	from time.Time
	rows []spec.SpoolEvent
}

// EventsOfKind is the client's, one kind's events as held; of every kind only
// that there are none is. What a row's Data holds is held too, so it is read
// and never changed.
func (f *fleetDatabase) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	if none, _ := f.ended(project, kind, startOf(from, nil)); none {
		return nil, nil
	}
	if kind == "" {
		return f.Client.EventsOfKind(ctx, project, kind, from, to)
	}
	key := project + "\x00" + kind
	held, ok, drops := f.kept.kinds.held(key)
	if ok && !from.Before(held[0].from) {
		return within(held[0].rows, from, to), nil
	}
	rows, err := f.Client.EventsOfKind(ctx, project, kind, from, ahead)
	if err != nil {
		return nil, err
	}
	if len(rows) <= heldMost {
		f.kept.kinds.hold(key, []eventsRead{{from: from, rows: rows}}, drops)
	}
	return within(rows, from, to), nil
}

// within is a copy of those of rows, oldest first, that are from from to to,
// nil for none.
func within(rows []spec.SpoolEvent, from, to time.Time) []spec.SpoolEvent {
	from, to = from.Truncate(time.Microsecond), to.Truncate(time.Microsecond) // the store's precision
	var out []spec.SpoolEvent
	for _, e := range rows {
		if !e.TS.Before(from) && !e.TS.After(to) {
			out = append(out, e)
		}
	}
	return out
}

// runsRead is the job runs that started at since or later.
type runsRead struct {
	since time.Time
	rows  []spec.JobRun
}

// JobRuns is the client's, as held; a page of them is asked for. What a run's
// values point to is held too, so it is read and never changed.
func (m *machineDatabase) JobRuns(ctx context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	if ask.After != nil || ask.Limit > 0 {
		return m.Client.JobRuns(ctx, ask)
	}
	key := ask.Machine + "\x00" + ask.Agent
	held, ok, drops := m.runs.held(key)
	if ok && !ask.Since.Before(held[0].since) {
		var out []spec.JobRun
		for _, r := range held[0].rows {
			if ask.Asks(r) {
				out = append(out, r)
			}
		}
		return out, nil
	}
	rows, err := m.Client.JobRuns(ctx, ask)
	if err != nil {
		return nil, err
	}
	if len(rows) <= heldMost {
		m.runs.hold(key, []runsRead{{since: ask.Since, rows: rows}}, drops)
	}
	return slices.Clone(rows), nil
}
