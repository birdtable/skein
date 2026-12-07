//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The rows a fleet's Orchestrator writes in the fleet's database: who
// orchestrates the fleet (fleet_orchestrator), what the fleet still has to
// do (queue) and its timers (timers), as the record schema declares them
// (schema/record, tables_live.go). Each is written over as it changes. The
// writes go through the Writer, in its transactions; the reads go to the
// database and see what has committed.

// Where a fleet's Orchestrator runs: fleet_orchestrator.place.
const (
	PlaceMachine = "machine"
	PlaceServer  = "server"
)

// An Orchestrator is the one place that orchestrates a fleet.
type Orchestrator struct {
	Project string
	Place   string // PlaceMachine or PlaceServer
	Machine string // the machine, when Place is PlaceMachine; "" otherwise
	Since   time.Time
	// HandedFrom is the machine that orchestrated before, "" when none did.
	HandedFrom string
	// Protocol is the message version it speaks to its hosts, above 0.
	Protocol int
}

// A Queued is one thing a fleet still has to do. Seq orders it within the
// fleet; the zero NotBefore is no earliest time, and "" WorkItem and Machine
// are none.
type Queued struct {
	Project   string
	Seq       int64
	Action    string // start, wake, park or send
	Agent     string
	WorkItem  string
	Machine   string
	NotBefore time.Time
	State     string // waiting, sent or done
	Attempts  int
	CreatedAt time.Time
}

// A Timer is one timer of a fleet. Every 0 fires once; the zero LastFiredAt
// has not fired yet, and "" Agent is for no one agent.
type Timer struct {
	Project     string
	Name        string
	Every       time.Duration
	FiresAt     time.Time
	Action      string
	Agent       string
	LastFiredAt time.Time
}

// errNoProject is a row handed in with no fleet.
var errNoProject = errors.New("a fleet's row names no project")

// PutOrchestrator records o as the fleet's Orchestrator, in place of the
// one recorded before.
func (w *Writer) PutOrchestrator(ctx context.Context, o Orchestrator) error {
	if o.Project == "" {
		return errNoProject
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO fleet_orchestrator
			(project, place, machine, since, handed_from, protocol_version) VALUES (?, ?, ?, ?, ?, ?)`,
			o.Project, o.Place, null(o.Machine), o.Since.UTC(), null(o.HandedFrom), o.Protocol)
		if err != nil {
			return fmt.Errorf("record %s's orchestrator: %w", o.Project, err)
		}
		return nil
	})
}

// Orchestrator is the fleet's recorded Orchestrator, and false when none is
// recorded.
func (w *Writer) Orchestrator(ctx context.Context, project string) (Orchestrator, bool, error) {
	o := Orchestrator{Project: project}
	var machine, from sql.NullString
	err := w.s.db.QueryRowContext(ctx,
		`SELECT place, machine, since, handed_from, protocol_version FROM fleet_orchestrator WHERE project = ?`,
		project).Scan(&o.Place, &machine, &o.Since, &from, &o.Protocol)
	if errors.Is(err, sql.ErrNoRows) {
		return Orchestrator{}, false, nil
	}
	if err != nil {
		return Orchestrator{}, false, fmt.Errorf("read %s's orchestrator: %w", project, err)
	}
	o.Machine, o.HandedFrom, o.Since = machine.String, from.String, o.Since.UTC()
	return o, true, nil
}

// PutQueued puts q in the fleet's queue at its Seq, in place of what was
// there.
func (w *Writer) PutQueued(ctx context.Context, q Queued) error {
	if q.Project == "" {
		return errNoProject
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO queue
			(project, seq, action, agent, work_item, machine, not_before, state, attempts, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			q.Project, q.Seq, q.Action, q.Agent, null(q.WorkItem), null(q.Machine), nullTime(q.NotBefore),
			q.State, q.Attempts, q.CreatedAt.UTC())
		if err != nil {
			return fmt.Errorf("queue %s for %s in %s: %w", q.Action, q.Agent, q.Project, err)
		}
		return nil
	})
}

// Queued is what the fleet still has to do: its queue's rows not done, in
// Seq order.
func (w *Writer) Queued(ctx context.Context, project string) (out []Queued, err error) {
	rs, err := w.s.db.QueryContext(ctx, `SELECT seq, action, agent, work_item, machine, not_before, state, attempts, created_at
		FROM queue WHERE project = ? AND state <> 'done' ORDER BY seq`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's queue: %w", project, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		q := Queued{Project: project}
		var item, machine sql.NullString
		var notBefore sql.NullTime
		if serr := rs.Scan(&q.Seq, &q.Action, &q.Agent, &item, &machine, &notBefore, &q.State, &q.Attempts, &q.CreatedAt); serr != nil {
			return nil, fmt.Errorf("read a row of %s's queue: %w", project, serr)
		}
		q.WorkItem, q.Machine, q.NotBefore, q.CreatedAt = item.String, machine.String, timeOf(notBefore), q.CreatedAt.UTC()
		out = append(out, q)
	}
	return out, rs.Err()
}

// PutTimer sets the fleet's timer t.Name to t, in place of what it was.
func (w *Writer) PutTimer(ctx context.Context, t Timer) error {
	if t.Project == "" {
		return errNoProject
	}
	if t.Every < 0 {
		return fmt.Errorf("timer %s of %s repeats every %s, which is no time", t.Name, t.Project, t.Every)
	}
	var every sql.NullInt64
	if t.Every > 0 {
		every = sql.NullInt64{Int64: t.Every.Microseconds(), Valid: true}
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		// The driver binds no interval, so every goes in as microseconds.
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO timers
			(project, name, every, fires_at, action, agent, last_fired_at)
			VALUES (?, ?, to_microseconds(?), ?, ?, ?, ?)`,
			t.Project, t.Name, every, t.FiresAt.UTC(), t.Action, null(t.Agent), nullTime(t.LastFiredAt))
		if err != nil {
			return fmt.Errorf("set timer %s of %s: %w", t.Name, t.Project, err)
		}
		return nil
	})
}

// Timers are the fleet's timers, the next to fire first.
func (w *Writer) Timers(ctx context.Context, project string) (out []Timer, err error) {
	rs, err := w.s.db.QueryContext(ctx, `SELECT name, epoch_us(every), fires_at, action, agent, last_fired_at
		FROM timers WHERE project = ? ORDER BY fires_at, name`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's timers: %w", project, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		t := Timer{Project: project}
		var every sql.NullInt64
		var agent sql.NullString
		var last sql.NullTime
		if serr := rs.Scan(&t.Name, &every, &t.FiresAt, &t.Action, &agent, &last); serr != nil {
			return nil, fmt.Errorf("read a timer of %s: %w", project, serr)
		}
		t.Every, t.Agent, t.LastFiredAt, t.FiresAt = time.Duration(every.Int64)*time.Microsecond, agent.String, timeOf(last), t.FiresAt.UTC()
		out = append(out, t)
	}
	return out, rs.Err()
}

// null is s as a column that may be NULL: "" is NULL.
func null(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// nullTime is t as a column that may be NULL: the zero time is NULL.
func nullTime(t time.Time) sql.NullTime { return sql.NullTime{Time: t.UTC(), Valid: !t.IsZero()} }

// timeOf is a NULL-able time column as a time: NULL is the zero time.
func timeOf(t sql.NullTime) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time.UTC()
}
