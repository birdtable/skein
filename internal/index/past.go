package index

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// past is what source's rows hold, as fact.Fold says: the newest steps and
// messages of each, all of them for 0.
func past(ctx context.Context, tx *sql.Tx, source SourceID, steps, messages int) (fact.Past, error) {
	var p fact.Past
	q := pastQuery{ctx, tx, source}
	for _, read := range []func() error{
		func() error { return q.each("minutes", stPastMinutes, 0, minutesInto(&p)) },
		func() error { return q.each("steps", stPastSteps, steps, stepsInto(&p)) },
		func() error { return q.each("sent", stPastSent, messages, sentInto(&p)) },
		func() error { return q.each("received", stPastReceived, messages, receivedInto(&p)) },
		func() error { return q.each("compactions", stPastCompactions, 0, timesInto(&p.Compactions)) },
		func() error { return q.each("starts", stPastStarts, 0, timesInto(&p.Starts)) },
		func() error { return q.each("mcp", stPastMCP, 0, mcpInto(&p)) },
		func() error { return q.each("backgrounds", stPastBackgrounds, 0, backgroundsInto(&p)) },
	} {
		if err := read(); err != nil {
			return fact.Past{}, err
		}
	}
	return p, nil
}

type pastQuery struct {
	ctx    context.Context
	tx     *sql.Tx
	source SourceID
}

// each reads every row st gives for the source by scan; a statement that
// takes :n, the newest n of them, all when n is 0 or less.
func (q pastQuery) each(what, st string, n int, scan func(*sql.Rows) error) error {
	args := []any{sql.Named("s", q.source)}
	if strings.Contains(st, ":n") {
		if n <= 0 {
			n = -1
		}
		args = append(args, sql.Named("n", n))
	}
	rows, err := q.tx.QueryContext(q.ctx, st, args...)
	if err != nil {
		return fmt.Errorf("past %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("past %s: %w", what, err)
		}
	}
	return rows.Err()
}

func minutesInto(p *fact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var m fact.Minute
		var minute int64
		var context sql.NullInt64
		if err := r.Scan(&minute, &m.Turns, &m.Replies, &m.Tools, &m.Errors, &m.In, &m.Out, &m.CacheRead, &m.CacheWrite, &context); err != nil {
			return err
		}
		m.At, m.Context, m.HasContext = at(minute*60000), context.Int64, context.Valid
		p.Minutes = append(p.Minutes, m)
		return nil
	}
}

func stepsInto(p *fact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var a fact.Action
		var when int64
		var target sql.NullString
		var ok sql.NullBool
		var ended sql.NullInt64
		if err := r.Scan(&a.ID, &when, &a.Tool, &target, &ok, &ended); err != nil {
			return err
		}
		a.At, a.Target, a.OK, a.EndedAt = at(when), target.String, boolOr(ok), atOr(ended)
		p.Steps = append(p.Steps, a)
		return nil
	}
}

func sentInto(p *fact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var m fact.Sent
		var to, summary, sum, id sql.NullString
		var ok sql.NullBool
		var n sql.NullInt64
		var when int64
		if err := r.Scan(&m.Action, &to, &summary, &sum, &id, &ok, &n, &when, &m.Offset); err != nil {
			return err
		}
		m.ToName, m.Summary, m.TextSum, m.MsgID, m.OK, m.LineBytes, m.At = to.String, summary.String, sum.String, id.String, boolOr(ok), n.Int64, at(when)
		p.Sent = append(p.Sent, m)
		return nil
	}
}

func receivedInto(p *fact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var m fact.Received
		var session, from, sum, id sql.NullString
		var when int64
		if err := r.Scan(&session, &from, &sum, &id, &m.Seq, &when, &m.LineBytes, &m.Offset); err != nil {
			return err
		}
		m.Session, m.From, m.TextSum, m.MsgID, m.At = session.String, from.String, sum.String, id.String, at(when)
		p.Received = append(p.Received, m)
		return nil
	}
}

func timesInto(to *[]time.Time) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var when int64
		if err := r.Scan(&when); err != nil {
			return err
		}
		*to = append(*to, at(when))
		return nil
	}
}

func mcpInto(p *fact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var h fact.MCPHour
		var hour, last int64
		if err := r.Scan(&hour, &h.Tool, &h.Calls, &h.Errors, &last); err != nil {
			return err
		}
		h.Hour, h.Last = at(hour), at(last)
		p.MCP = append(p.MCP, h)
		return nil
	}
}

func backgroundsInto(p *fact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var b fact.Background
		var session, what, task sql.NullString
		var when int64
		var ended, tokens sql.NullInt64
		if err := r.Scan(&b.Action, &session, &b.Kind, &what, &b.Status, &task, &when, &ended, &tokens, &b.Async, &b.Offset); err != nil {
			return err
		}
		b.Session, b.What, b.Task, b.At, b.EndedAt = session.String, what.String, task.String, at(when), atOr(ended)
		if tokens.Valid {
			b.Tokens = &tokens.Int64
		}
		p.Backgrounds = append(p.Backgrounds, b)
		return nil
	}
}

// boolOr is v, nil when NULL.
func boolOr(v sql.NullBool) *bool {
	if !v.Valid {
		return nil
	}
	return &v.Bool
}
