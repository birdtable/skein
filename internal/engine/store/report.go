//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Report is spec.ReportRows' Report over the fleet's rows.
func (w *Writer) Report(ctx context.Context, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	return reportOf(ctx, w.s.db, q)
}

// reportOf is q's answer from db: each agent's main sessions in the span,
// then the tokens of every call of its sessions in the span, then the notes
// delivered to them. A session no agent claims is no row.
func reportOf(ctx context.Context, db *sql.DB, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	by := map[string]*spec.ReportAgent{}
	var order []string
	agent := func(name string) *spec.ReportAgent {
		if a, ok := by[name]; ok {
			return a
		}
		by[name] = &spec.ReportAgent{Agent: name, Sessions: []spec.ReportSession{}, Kinds: []spec.ReportKind{}}
		order = append(order, name)
		return by[name]
	}
	if err := reportSessions(ctx, db, q, agent); err != nil {
		return nil, fmt.Errorf("read %s's sessions: %w", q.Project, err)
	}
	if err := reportTokens(ctx, db, q, agent); err != nil {
		return nil, fmt.Errorf("read %s's tokens: %w", q.Project, err)
	}
	if err := reportKinds(ctx, db, q, agent); err != nil {
		return nil, fmt.Errorf("read %s's tokens by kind: %w", q.Project, err)
	}
	if err := reportNotes(ctx, db, q, agent); err != nil {
		return nil, fmt.Errorf("read %s's notes: %w", q.Project, err)
	}
	out := make([]spec.ReportAgent, 0, len(order))
	slices.Sort(order)
	for _, name := range order {
		out = append(out, *by[name])
	}
	return out, nil
}

// reportSessions are the main sessions that ran in the span, by agent and
// start, each with whether a note delivered within q's WakeWithin of its
// start, the start in the span, was its first prompt: the wake that started
// it. A session's transcript is its own transcript_path where set, else the
// path of the source it was read from, which is where the intake leaves it.
func reportSessions(ctx context.Context, db *sql.DB, q spec.ReportAsk, agent func(string) *spec.ReportAgent) (err error) {
	rows, err := db.QueryContext(ctx, `SELECT s.agent, s.id, s.started_at, coalesce(s.transcript_path, src.path, ''),
		s.started_at >= ? AND EXISTS (SELECT 1 FROM messages m WHERE m.to_session_id = s.id
			AND abs(epoch_ms(m.delivered_at) - epoch_ms(s.started_at)) <= ?)
		FROM sessions s LEFT JOIN sources src ON src.id = s.source_id AND src.kind = 'transcript'
		WHERE s.project = ? AND s.agent IS NOT NULL AND s.kind = 'main'
			AND s.started_at <= ? AND (s.ended_at IS NULL OR s.ended_at >= ?)
		ORDER BY s.agent, s.started_at, s.id`, q.From.UTC(), wakeWithin(q).Milliseconds(), q.Project, q.To.UTC(), q.From.UTC())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var name string
		s := spec.ReportSession{Sent: []spec.ReportSent{}}
		if err := rows.Scan(&name, &s.ID, &s.Started, &s.Transcript, &s.Woke); err != nil {
			return err
		}
		s.Started = s.Started.UTC()
		a := agent(name)
		a.Sessions = append(a.Sessions, s)
	}
	return rows.Err()
}

// reportTokens are the four counts of every call in the span of each
// agent's sessions, its subagents' among them; a call with a count unread
// is counted in Unread and adds nothing.
func reportTokens(ctx context.Context, db *sql.DB, q spec.ReportAsk, agent func(string) *spec.ReportAgent) (err error) {
	const read = `(c.tokens_in IS NOT NULL AND c.tokens_out IS NOT NULL AND c.cache_read IS NOT NULL AND c.cache_write IS NOT NULL)`
	rows, err := db.QueryContext(ctx, `SELECT s.agent,
		sum(CASE WHEN `+read+` THEN c.tokens_in ELSE 0 END),
		sum(CASE WHEN `+read+` THEN c.tokens_out ELSE 0 END),
		sum(CASE WHEN `+read+` THEN c.cache_read ELSE 0 END),
		sum(CASE WHEN `+read+` THEN c.cache_write ELSE 0 END),
		sum(CASE WHEN `+read+` THEN 0 ELSE 1 END)
		FROM api_calls c JOIN sessions s ON s.id = c.session_id
		WHERE s.project = ? AND s.agent IS NOT NULL AND c."at" >= ? AND c."at" <= ?
		GROUP BY s.agent`, q.Project, q.From.UTC(), q.To.UTC())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var name string
		var n [5]int64
		if err := rows.Scan(&name, &n[0], &n[1], &n[2], &n[3], &n[4]); err != nil {
			return err
		}
		a := agent(name)
		a.Input, a.Output, a.CacheRead, a.CacheWrite, a.Unread = n[0], n[1], n[2], n[3], n[4]
	}
	return rows.Err()
}

// reportKinds are each agent's tokens in the span by the kind of action
// that spent them and the calls' model and effort: kind_tokens_v over the
// span's calls, as skein usage reads it over the week's.
func reportKinds(ctx context.Context, db *sql.DB, q spec.ReportAsk, agent func(string) *spec.ReportAgent) (err error) {
	src, err := overWeek("kind_tokens_v")
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, src+` SELECT agent, kind, tool, model, effort, actions, out_tokens, in_tokens, in_unread
		FROM kind_tokens_v WHERE project = ? AND agent IS NOT NULL
		ORDER BY agent, kind, coalesce(tool, ''), coalesce(model, ''), coalesce(effort, '')`,
		q.From.UTC(), q.To.UTC(), q.Project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var name string
		var k spec.ReportKind
		var tool, model, effort sql.NullString
		var outT, inT sql.NullFloat64
		if err := rows.Scan(&name, &k.Kind, &tool, &model, &effort, &k.Actions, &outT, &inT, &k.InUnread); err != nil {
			return err
		}
		k.Tool, k.Model, k.Effort, k.Out, k.In = tool.String, model.String, effort.String, outT.Float64, inT.Float64
		a := agent(name)
		a.Kinds = append(a.Kinds, k)
	}
	return rows.Err()
}

// reportNotes are the notes delivered in the span to each agent's sessions.
func reportNotes(ctx context.Context, db *sql.DB, q spec.ReportAsk, agent func(string) *spec.ReportAgent) (err error) {
	rows, err := db.QueryContext(ctx, `SELECT s.agent, count(*)
		FROM messages m JOIN sessions s ON s.id = m.to_session_id
		WHERE s.project = ? AND s.agent IS NOT NULL AND m.delivered_at >= ? AND m.delivered_at <= ?
		GROUP BY s.agent`, q.Project, q.From.UTC(), q.To.UTC())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var name string
		var n sql.NullInt64
		if err := rows.Scan(&name, &n); err != nil {
			return err
		}
		agent(name).Notes = n.Int64
	}
	return rows.Err()
}

// wakeWithin is q's WakeWithin, a minute where it sets none.
func wakeWithin(q spec.ReportAsk) time.Duration {
	if q.WakeWithin > 0 {
		return q.WakeWithin
	}
	return time.Minute
}
