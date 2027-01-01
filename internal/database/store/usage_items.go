//go:build cgo

package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each agent's tokens on each open item, as call_ticket_v gives a call its
// item, read without the view: its range joins and subagent_ticket_v's
// walk over every tool call need more than the whole read's 32 MiB. The
// work rows, the NOW lines' rows, the sessions and the spawns are small
// and read whole into Go; the calls that can give an open item are
// scanned once, in no order, and each is given its item here by the
// record's precedence. TestUsageStreamAnswersAsTheViews holds the answer
// to the view's.

// workRow is a row of work_all_v: a work row, or a NOW line's with how
// "now-line".
type workRow struct {
	how, ticket    string
	from           time.Time
	to             sql.NullTime
	source, offset int64
}

// rank is the row's precedence, lowest first: dispatch, pr-link, branch,
// then a NOW line.
func (w workRow) rank() int {
	switch w.how {
	case "dispatch":
		return 0
	case "pr-link":
		return 1
	case "branch":
		return 2
	}
	return 3
}

// covers is whether the row is open at t.
func (w workRow) covers(t time.Time) bool {
	return !t.Before(w.from) && (!w.to.Valid || t.Before(w.to.Time))
}

// beats is call_ticket_v's order of two rows open at one call: the lower
// rank, then the newer from (to the millisecond), then the lower source
// and offset.
func (w workRow) beats(x workRow) bool {
	return cmp.Or(cmp.Compare(w.rank(), x.rank()), cmp.Compare(x.from.UnixMilli(), w.from.UnixMilli()),
		cmp.Compare(w.source, x.source), cmp.Compare(w.offset, x.offset)) < 0
}

// session is a row of sessions as the item read needs it.
type session struct {
	project sql.NullString
	agent   sql.NullString
	parent  sql.NullString
	started time.Time
}

// itemData is what gives a call its item: every session, its work rows and
// the times each was spawned, and the items that ended.
type itemData struct {
	sessions  map[string]session
	work      map[string][]workRow
	spawns    map[string][]time.Time
	ended     map[string]bool
	inherited map[string]string // a subagent's item, its parent's at its spawn; "" for none
}

// itemCalls are the calls of the sessions in the list after it, up to the
// ask's end. The list is joined and not asked with IN: a join's keys reach the
// scan as its filter, and an IN of more than a few is a join that hands every
// call the fleet ever made to it.
const itemCalls = `SELECT c.session_id, c.tokens_in, c.tokens_out, c.cache_write, c."at"
  FROM api_calls c JOIN (SELECT unnest([%s]) AS id) o ON o.id = c.session_id WHERE c."at" <= ?`

// openSessions are project's claimed sessions a call of which can be on an open
// item, in order: one with a row of its own on an item not merged or closed,
// and a subagent with no row of its own whose inherited item is open.
func (d *itemData) openSessions(project string) []string {
	var out []string
	for id := range d.agentsOf(project) {
		rows, own := d.work[id]
		open := slices.ContainsFunc(rows, func(w workRow) bool { return !d.ended[w.ticket] })
		if !own {
			t := d.inherit(id)
			open = t != "" && !d.ended[t]
		}
		if open {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// withEnded is the WITH that makes ended: the items whose latest outcome,
// as ticket_outcome_v takes it, is merged or closed.
func withEnded() (string, error) {
	var w with
	if err := w.views("ticket_outcome_v"); err != nil {
		return "", err
	}
	w.raw(`ended AS (SELECT ticket FROM ticket_outcome_v WHERE ended IN ('merged', 'closed_unmerged'))`)
	return w.String(), nil
}

// itemKey is a row of the answer's items.
type itemKey struct{ agent, item string }

// itemTokens are each agent's tokens on each open item, every call that
// call_ticket_v gives the item up to the ask's end; a call two rows tie
// for counts on both, as the view gives it both.
func itemTokens(ctx context.Context, db rowsDB, q spec.UsageAsk, d *itemData, out *spec.FleetUsage) (err error) {
	open := d.openSessions(q.Project)
	if len(open) == 0 {
		return nil
	}
	args := make([]any, 0, len(open)+1)
	for _, id := range open {
		args = append(args, id)
	}
	list := strings.TrimSuffix(strings.Repeat("?, ", len(open)), ", ")
	rows, err := db.QueryContext(ctx, fmt.Sprintf(itemCalls, list), append(args, q.To.UTC())...)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	sums := map[itemKey]*spec.ItemTokens{}
	for rows.Next() {
		var id string
		var in, outT, write sql.NullInt64
		var at time.Time
		if err := rows.Scan(&id, &in, &outT, &write, &at); err != nil {
			return err
		}
		agent := d.sessions[id].agent.String
		for _, item := range d.items(id, at) {
			if d.ended[item] {
				continue
			}
			k := itemKey{agent, item}
			s := sums[k]
			if s == nil {
				s = &spec.ItemTokens{Agent: agent, Item: item}
				sums[k] = s
			}
			addCall(s, in, outT, write)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, s := range sums {
		out.Items = append(out.Items, *s)
	}
	slices.SortFunc(out.Items, func(a, b spec.ItemTokens) int {
		return cmp.Or(cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Item, b.Item))
	})
	return nil
}

// addCall adds a call's tokens to s, or counts the call as unread where one
// of its figures is.
func addCall(s *spec.ItemTokens, figures ...sql.NullInt64) {
	var sum int64
	for _, f := range figures {
		if !f.Valid {
			s.UnreadCalls++
			return
		}
		sum += f.Int64
	}
	s.Tokens += sum
}

// items are the items call_ticket_v gives a call of session id at at: the
// best of the session's rows open then, each row that ties for best, or
// with no row of its own at all, a subagent's inherited item.
func (d *itemData) items(id string, at time.Time) []string {
	rows, ok := d.work[id]
	if !ok {
		if t := d.inherit(id); t != "" {
			return []string{t}
		}
		return nil
	}
	var best []workRow
	for _, w := range rows {
		if !w.covers(at) {
			continue
		}
		switch {
		case len(best) == 0 || w.beats(best[0]):
			best = append(best[:0], w)
		case !best[0].beats(w):
			best = append(best, w)
		}
	}
	out := make([]string, len(best))
	for i, w := range best {
		out[i] = w.ticket
	}
	return out
}

// inherit is subagent_ticket_v's item for session id: up to four levels of
// parents, at each the parent's rows open when the level below was
// spawned (or started, where no tool call spawned it), the nearest level
// with one, then the best rank and the newest from.
func (d *itemData) inherit(id string) string {
	if t, ok := d.inherited[id]; ok {
		return t
	}
	var best *workRow
	cur := id
	child, ok := d.sessions[cur]
	for depth := 1; depth <= 4 && ok && child.parent.Valid && best == nil; depth++ {
		times := d.spawns[cur]
		if len(times) == 0 {
			times = []time.Time{child.started}
		}
		for _, w := range d.work[child.parent.String] {
			for _, t := range times {
				if w.covers(t) && (best == nil || w.rank() < best.rank() || (w.rank() == best.rank() && w.from.After(best.from))) {
					best = &w
				}
			}
		}
		cur = child.parent.String
		child, ok = d.sessions[cur]
	}
	t := ""
	if best != nil {
		t = best.ticket
	}
	d.inherited[id] = t
	return t
}

// agentsOf is each claimed session of project's agent.
func (d *itemData) agentsOf(project string) map[string]string {
	out := map[string]string{}
	for id, s := range d.sessions {
		if s.project.Valid && s.project.String == project && s.agent.Valid {
			out[id] = s.agent.String
		}
	}
	return out
}

// readItemData reads every session, work row, NOW line's row and spawn,
// and the ended items.
func readItemData(ctx context.Context, db rowsDB) (*itemData, error) {
	ended, err := withEnded()
	if err != nil {
		return nil, err
	}
	d := &itemData{sessions: map[string]session{}, work: map[string][]workRow{},
		spawns: map[string][]time.Time{}, ended: map[string]bool{}, inherited: map[string]string{}}
	reads := []struct {
		q   string
		row func(*sql.Rows) error
	}{
		{`SELECT id, project, agent, parent_session_id, started_at FROM sessions`, func(r *sql.Rows) error {
			var id string
			var s session
			err := r.Scan(&id, &s.project, &s.agent, &s.parent, &s.started)
			d.sessions[id] = s
			return err
		}},
		{`SELECT session_id, how, from_at, to_at, ticket, source_id, at_offset FROM work
		  UNION ALL SELECT session_id, 'now-line', from_at, to_at, ticket, source_id, at_offset FROM now_work`, func(r *sql.Rows) error {
			var id string
			var w workRow
			err := r.Scan(&id, &w.how, &w.from, &w.to, &w.ticket, &w.source, &w.offset)
			d.work[id] = append(d.work[id], w)
			return err
		}},
		{`SELECT spawned_session_id, "at" FROM tool_calls WHERE spawned_session_id IS NOT NULL`, func(r *sql.Rows) error {
			var id string
			var at time.Time
			err := r.Scan(&id, &at)
			d.spawns[id] = append(d.spawns[id], at)
			return err
		}},
		{ended + ` SELECT ticket FROM ended`, func(r *sql.Rows) error {
			var t string
			err := r.Scan(&t)
			d.ended[t] = true
			return err
		}},
	}
	for _, r := range reads {
		if err := scanAll(ctx, db, r.q, r.row); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// scanAll runs q and hands each row to row.
func scanAll(ctx context.Context, db rowsDB, q string, row func(*sql.Rows) error) (err error) {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		if err := row(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
