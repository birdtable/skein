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
)

// factWrite writes one note's facts as rows of the record, each as the
// index's statement for it did: a fact put again keeps its row, a call
// keeps the largest output its lines gave, an action is ended by its
// result, and a session another file names first is a row to fill.
type factWrite struct {
	ctx      context.Context
	tx       *sql.Tx
	source   int64
	machine  string // the machine that read the file
	sessions map[string]bool
	agents   map[[2]string]bool // project and agent whose now_work moves
}

func (w factWrite) facts(f transcriptfact.Facts) error {
	w.sessions, w.agents = map[string]bool{}, map[[2]string]bool{}
	for _, write := range []func(transcriptfact.Facts) error{ // sessions first, so a fact's session is its own row and not a stub
		w.sessionsOf, w.promptsOf, w.callsOf, w.actionsOf, w.messagesOf, w.compactionsOf, w.failuresOf, w.totalsOf,
		w.workOf, w.outcomesOf, w.artifactsOf, w.receivedOf, w.backgroundsOf, w.startsOf, w.nowLinesOf, w.jobTakesOf,
	} {
		if err := write(f); err != nil {
			return err
		}
	}
	return w.nowWork()
}

func (w factWrite) exec(q string, args ...any) error {
	_, err := w.tx.ExecContext(w.ctx, q, args...)
	return refusedRow(err)
}

// stub makes sure session has a row, so a fact can name it before its own
// file is read: the session's own fact fills it.
func (w factWrite) stub(session string, at time.Time) error {
	if session == "" || w.sessions[session] {
		return nil
	}
	w.sessions[session] = true
	return w.exec(`INSERT INTO sessions (id, machine, kind, source_id, started_at) VALUES (?, ?, 'main', ?, ?)
		ON CONFLICT (id) DO NOTHING`, session, w.machine, w.source, at.UTC())
}

func (w factWrite) sessionsOf(f transcriptfact.Facts) error {
	for _, s := range f.Sessions {
		if err := w.stub(s.Parent, s.StartedAt); err != nil {
			return err
		}
		w.sessions[s.ID] = true
		if s.Project != "" && s.Agent != "" && s.Kind == transcriptfact.Main {
			w.agents[[2]string{s.Project, s.Agent}] = true
		}
		if err := w.exec(`INSERT INTO sessions (id, machine, kind, source_id, project, agent, parent_session_id, started_at, ended_at, "end", exit)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET kind = excluded.kind, parent_session_id = excluded.parent_session_id,
				project = coalesce(excluded.project, project), agent = coalesce(excluded.agent, agent),
				started_at = least(started_at, excluded.started_at), ended_at = coalesce(excluded.ended_at, ended_at),
				"end" = coalesce(excluded."end", "end"), exit = coalesce(excluded.exit, exit)`,
			s.ID, cmp.Or(s.Machine, w.machine), s.Kind, w.source, null(s.Project), null(s.Agent), null(s.Parent),
			s.StartedAt.UTC(), nullTime(s.EndedAt), null(s.End), s.Exit); err != nil {
			return fmt.Errorf("session %s: %w", s.ID, err)
		}
	}
	return nil
}

// promptsOf writes each prompt as a step: its order in its session is
// where its line starts.
func (w factWrite) promptsOf(f transcriptfact.Facts) error {
	for _, p := range f.Prompts {
		if err := w.stub(p.Session, p.At); err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO steps (id, session_id, seq, started_at, origin, from_action_id, permission_mode, source_id, at_offset)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
			p.ID, p.Session, p.Offset, p.At.UTC(), null(p.Origin), null(p.FromAction), null(p.PermissionMode), w.source, p.Offset); err != nil {
			return fmt.Errorf("prompt %s: %w", p.ID, err)
		}
	}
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

func (w factWrite) callsOf(f transcriptfact.Facts) error {
	for _, c := range f.Calls {
		if err := w.stub(c.Session, c.At); err != nil {
			return err
		}
		native, err := json.Marshal(callNative{Cache5m: c.Cache5m, Cache1h: c.Cache1h, WebSearches: c.WebSearches,
			ServiceTier: c.ServiceTier, Speed: c.Speed, Sidechain: c.Sidechain, Branch: c.Branch})
		if err != nil {
			return err
		}
		var dur any
		if c.Duration != nil {
			dur = c.Duration.Milliseconds()
		}
		if err := w.exec(`INSERT INTO api_calls (id, step_id, session_id, seq, "at", model, requested_model, effort, stop_reason,
				duration_ms, tokens_in, tokens_out, reasoning_out, cache_read, cache_write, native, machine, endpoint, source_id, at_offset)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET tokens_out = greatest(tokens_out, excluded.tokens_out),
				reasoning_out = greatest(reasoning_out, excluded.reasoning_out),
				stop_reason = coalesce(excluded.stop_reason, stop_reason),
				native = json_merge_patch(native, json_object('web_searches', greatest(
					coalesce(CAST(json_extract(native, '$.web_searches') AS BIGINT), 0),
					coalesce(CAST(json_extract(excluded.native, '$.web_searches') AS BIGINT), 0))))`,
			c.ID, null(c.Prompt), c.Session, c.Seq, c.At.UTC(), null(c.Model), null(c.RequestedModel), null(c.Effort),
			null(c.StopReason), dur, c.In, c.Out, c.Thinking, c.CacheRead, c.Cache5m+c.Cache1h, string(native),
			cmp.Or(c.Machine, w.machine), null(c.Endpoint), w.source, c.Offset); err != nil {
			return fmt.Errorf("call %s: %w", c.ID, err)
		}
	}
	return nil
}

// actionNative is what a tool call's record keeps of the runtime's own.
type actionNative struct {
	Async        bool   `json:"async"`
	Task         string `json:"task_id,omitempty"`
	ResultOffset *int64 `json:"result_offset,omitempty"`
}

func (w factWrite) actionsOf(f transcriptfact.Facts) error {
	for _, a := range f.Actions {
		for _, s := range []string{a.Session, a.Spawned} {
			if err := w.stub(s, a.At); err != nil {
				return err
			}
		}
		native, err := json.Marshal(actionNative{Async: a.Async, Task: a.Task, ResultOffset: a.ResultOffset})
		if err != nil {
			return err
		}
		var sum any
		if a.TargetSum != nil {
			sum = hex.EncodeToString(a.TargetSum)
		}
		if err := w.exec(`INSERT INTO tool_calls (id, api_call_id, session_id, "at", tool, mcp_server, target, target_sum, ok, ended_at,
				result_bytes, spawned_session_id, source_id, at_offset, native)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET ok = coalesce(excluded.ok, ok), ended_at = coalesce(excluded.ended_at, ended_at),
				result_bytes = coalesce(excluded.result_bytes, result_bytes),
				spawned_session_id = coalesce(excluded.spawned_session_id, spawned_session_id),
				native = json_merge_patch(native, excluded.native)`,
			a.ID, null(a.Call), a.Session, a.At.UTC(), a.Tool, null(a.MCPServer), null(a.Target), sum, a.OK, nullTime(a.EndedAt),
			a.ResultBytes, null(a.Spawned), w.source, a.Offset, string(native)); err != nil {
			return fmt.Errorf("action %s: %w", a.ID, err)
		}
	}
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

func (w factWrite) messagesOf(f transcriptfact.Facts) error {
	for _, m := range f.Messages {
		if err := w.stub(m.To, m.DeliveredAt); err != nil {
			return err
		}
		native, err := json.Marshal(sentNative{ToName: m.ToName, Summary: m.Summary, TextSum: m.TextSum, MsgID: m.MsgID, OK: m.OK, LineBytes: m.LineBytes})
		if err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO messages (action_id, to_session_id, delivered_at, bytes, native) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (action_id) DO UPDATE SET to_session_id = coalesce(excluded.to_session_id, to_session_id),
				delivered_at = coalesce(excluded.delivered_at, delivered_at), native = json_merge_patch(native, excluded.native)`,
			m.Action, null(m.To), nullTime(m.DeliveredAt), m.Bytes, string(native)); err != nil {
			return fmt.Errorf("message %s: %w", m.Action, err)
		}
	}
	return nil
}
