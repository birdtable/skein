//go:build cgo

package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// factWrite is one note's facts as the statements that write them as rows
// of the record, each as the index's statement for it did: a fact put
// again keeps its row, a call keeps the largest output its lines gave, an
// action is ended by its result, and a session another file names first is
// a row to fill. A table's rows are one statement where its rows allow
// (factbatch.go), and the statements run in the order a row at a time ran.
type factWrite struct {
	source   int64
	machine  string // the machine that read the file
	sessions map[string]bool
	agents   map[[2]string]bool // project and agent whose now_work moves
	out      []stmt
}

// factStmts is the statements that write f's facts, read from source on
// machine.
func factStmts(f transcriptfact.Facts, source int64, machine string) ([]stmt, error) {
	w := &factWrite{source: source, machine: machine, sessions: map[string]bool{}, agents: map[[2]string]bool{}}
	for _, write := range []func(transcriptfact.Facts) error{ // sessions first, so a fact's session is its own row and not a stub
		w.sessionsOf, w.promptsOf, w.callsOf, w.actionsOf, w.messagesOf, w.compactionsOf, w.failuresOf, w.totalsOf,
		w.workOf, w.outcomesOf, w.artifactsOf, w.receivedOf, w.backgroundsOf, w.startsOf, w.nowLinesOf, w.jobTakesOf,
	} {
		if err := write(f); err != nil {
			return nil, err
		}
	}
	if err := w.nowWork(); err != nil {
		return nil, err
	}
	return w.out, nil
}

// execStmts runs ss in tx, in their order.
func execStmts(ctx context.Context, tx *sql.Tx, ss []stmt) error {
	for _, s := range ss {
		if _, err := tx.ExecContext(ctx, s.q, s.args...); err != nil {
			return fmt.Errorf("%s: %w", s.what, refusedRow(err))
		}
	}
	return nil
}

// exec adds one statement, what naming it in its error.
func (w *factWrite) exec(what, q string, args ...any) {
	w.out = append(w.out, stmt{what: what, q: q, args: args})
}

// emit adds the batches' statements, in their order, what naming them.
func (w *factWrite) emit(what string, bs ...*batch) {
	for _, b := range bs {
		for _, s := range b.stmts() {
			s.what = what
			w.out = append(w.out, s)
		}
	}
}

// stubs is a batch of the sessions facts name before their own file is
// read: the session's own fact fills each.
func stubs() *batch {
	return newBatch(`INSERT INTO sessions (id, machine, kind, source_id, started_at) VALUES `, ` ON CONFLICT (id) DO NOTHING`, 5)
}

// stub adds session to b, where no fact of the note named it before.
func (w *factWrite) stub(b *batch, session string, at time.Time) {
	if session == "" || w.sessions[session] {
		return
	}
	w.sessions[session] = true
	b.add([]any{session}, session, w.machine, "main", w.source, at.UTC())
}

// sessionRow is a session's row, made or filled: hot, as the intake writes
// one a session it reads.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var sessionRow = hot(`INSERT INTO sessions (id, machine, kind, source_id, project, agent, parent_session_id, started_at, ended_at, "end", exit)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET kind = excluded.kind, parent_session_id = excluded.parent_session_id,
				project = coalesce(excluded.project, project), agent = coalesce(excluded.agent, agent),
				started_at = least(started_at, excluded.started_at), ended_at = coalesce(excluded.ended_at, ended_at),
				"end" = coalesce(excluded."end", "end"), exit = coalesce(excluded.exit, exit)`)

// sessionsOf writes a statement a session, as a row at a time did: a note
// holds a session or two, and a parent's stub goes before its child's row.
func (w *factWrite) sessionsOf(f transcriptfact.Facts) error {
	for _, s := range f.Sessions {
		parent := stubs()
		w.stub(parent, s.Parent, s.StartedAt)
		w.emit("the stub of session "+s.Parent, parent)
		w.sessions[s.ID] = true
		if s.Project != "" && s.Agent != "" && s.Kind == transcriptfact.Main {
			w.agents[[2]string{s.Project, s.Agent}] = true
		}
		w.exec("session "+s.ID, sessionRow,
			s.ID, cmp.Or(s.Machine, w.machine), s.Kind, w.source, null(s.Project), null(s.Agent), null(s.Parent),
			s.StartedAt.UTC(), nullTime(s.EndedAt), null(s.End), s.Exit)
	}
	return nil
}

// promptsOf writes each prompt as a step: its order in its session is
// where its line starts.
func (w *factWrite) promptsOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO steps (id, session_id, seq, started_at, origin, from_action_id, permission_mode, source_id, at_offset)
			VALUES `, ` ON CONFLICT (id) DO NOTHING`, 9)
	for _, p := range f.Prompts {
		w.stub(st, p.Session, p.At)
		rows.add([]any{p.ID}, p.ID, p.Session, p.Offset, p.At.UTC(), null(p.Origin), null(p.FromAction), null(p.PermissionMode), w.source, p.Offset)
	}
	w.emit("the prompts", st, rows)
	return nil
}

// callNative is what a call's record keeps of the runtime's own: the
// cache's two tiers, its service tier and speed, its web searches, and
// whether it was a sidechain's, on which branch.
type callNative struct {
	Cache5m     int64  `json:"cache_5m"`
	Cache1h     int64  `json:"cache_1h"`
	WebSearches int64  `json:"web_searches"`
	ServiceTier string `json:"service_tier,omitempty"`
	Speed       string `json:"speed,omitempty"`
	Sidechain   bool   `json:"sidechain"`
	Branch      string `json:"branch,omitempty"`
}

func (w *factWrite) callsOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO api_calls (id, step_id, session_id, seq, "at", model, requested_model, effort, stop_reason,
				duration_ms, tokens_in, tokens_out, reasoning_out, cache_read, cache_write, native, machine, endpoint, source_id, at_offset)
			VALUES `, `
			ON CONFLICT (id) DO UPDATE SET tokens_out = greatest(tokens_out, excluded.tokens_out),
				reasoning_out = greatest(reasoning_out, excluded.reasoning_out),
				stop_reason = coalesce(excluded.stop_reason, stop_reason),
				native = json_merge_patch(native, json_object('web_searches', greatest(
					coalesce(CAST(json_extract(native, '$.web_searches') AS BIGINT), 0),
					coalesce(CAST(json_extract(excluded.native, '$.web_searches') AS BIGINT), 0))))`, 20)
	for _, c := range f.Calls {
		w.stub(st, c.Session, c.At)
		native, err := json.Marshal(callNative{Cache5m: c.Cache5m, Cache1h: c.Cache1h, WebSearches: c.WebSearches,
			ServiceTier: c.ServiceTier, Speed: c.Speed, Sidechain: c.Sidechain, Branch: c.Branch})
		if err != nil {
			return err
		}
		var dur any
		if c.Duration != nil {
			dur = c.Duration.Milliseconds()
		}
		rows.add([]any{c.ID}, c.ID, null(c.Prompt), c.Session, c.Seq, c.At.UTC(), null(c.Model), null(c.RequestedModel), null(c.Effort),
			null(c.StopReason), dur, c.In, c.Out, c.Thinking, c.CacheRead, c.Cache5m+c.Cache1h, string(native),
			cmp.Or(c.Machine, w.machine), null(c.Endpoint), w.source, c.Offset)
	}
	w.emit("the calls", st, rows)
	return nil
}

// actionNative is what a tool call's record keeps of the runtime's own.
type actionNative struct {
	Async        bool   `json:"async"`
	Task         string `json:"task_id,omitempty"`
	ResultOffset *int64 `json:"result_offset,omitempty"`
}

func (w *factWrite) actionsOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO tool_calls (id, api_call_id, session_id, "at", tool, mcp_server, target, target_sum, ok, ended_at,
				result_bytes, spawned_session_id, source_id, at_offset, native)
			VALUES `, `
			ON CONFLICT (id) DO UPDATE SET ok = coalesce(excluded.ok, ok), ended_at = coalesce(excluded.ended_at, ended_at),
				result_bytes = coalesce(excluded.result_bytes, result_bytes),
				spawned_session_id = coalesce(excluded.spawned_session_id, spawned_session_id),
				native = json_merge_patch(native, excluded.native)`, 15)
	for _, a := range f.Actions {
		for _, s := range []string{a.Session, a.Spawned} {
			w.stub(st, s, a.At)
		}
		native, err := json.Marshal(actionNative{Async: a.Async, Task: a.Task, ResultOffset: a.ResultOffset})
		if err != nil {
			return err
		}
		var sum any
		if a.TargetSum != nil {
			sum = hex.EncodeToString(a.TargetSum)
		}
		rows.add([]any{a.ID}, a.ID, null(a.Call), a.Session, a.At.UTC(), a.Tool, null(a.MCPServer), null(a.Target), sum, a.OK, nullTime(a.EndedAt),
			a.ResultBytes, null(a.Spawned), w.source, a.Offset, string(native))
	}
	w.emit("the tool calls", st, rows)
	return nil
}

// sentNative is what a sent message's record keeps of its line.
type sentNative struct {
	ToName    string `json:"to_name,omitempty"`
	Summary   string `json:"summary,omitempty"`
	TextSum   string `json:"text_sum,omitempty"`
	MsgID     string `json:"msg_id,omitempty"`
	OK        *bool  `json:"ok,omitempty"`
	LineBytes int64  `json:"line_bytes,omitempty"`
}

func (w *factWrite) messagesOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO messages (action_id, to_session_id, delivered_at, bytes, native) VALUES `, `
			ON CONFLICT (action_id) DO UPDATE SET to_session_id = coalesce(excluded.to_session_id, to_session_id),
				delivered_at = coalesce(excluded.delivered_at, delivered_at), native = json_merge_patch(native, excluded.native)`, 5)
	for _, m := range f.Messages {
		w.stub(st, m.To, m.DeliveredAt)
		native, err := json.Marshal(sentNative{ToName: m.ToName, Summary: m.Summary, TextSum: m.TextSum, MsgID: m.MsgID, OK: m.OK, LineBytes: m.LineBytes})
		if err != nil {
			return err
		}
		rows.add([]any{m.Action}, m.Action, null(m.To), nullTime(m.DeliveredAt), m.Bytes, string(native))
	}
	w.emit("the messages", st, rows)
	return nil
}

// putHostMessage puts the row of m, a message the Host sent, native its
// native column: before a transcript names it, or a repeat of it, which may
// set delivered_at and held and never clears delivered_at.
func putHostMessage(ctx context.Context, tx *sql.Tx, m spec.HostMessage, native string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO messages (action_id, to_session_id, delivered_at, bytes, held, thread, native)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (action_id) DO UPDATE SET
		to_session_id = coalesce(excluded.to_session_id, to_session_id),
		delivered_at = coalesce(delivered_at, excluded.delivered_at),
		held = excluded.held AND delivered_at IS NULL AND excluded.delivered_at IS NULL,
		native = excluded.native`,
		m.ID, null(m.Session), nullTime(m.Delivered), len(m.Text), m.Held != "" && m.Delivered.IsZero(), null(m.Thread), native)
	return err
}
