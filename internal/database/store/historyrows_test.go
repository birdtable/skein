//go:build cgo

package store

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A history is how much has happened in the made-up fleet acme and on its
// machine, box: how many days, at one rate, and how many job runs, all of them
// in the last week: a job asks a week of them, and a busy fleet's first week
// held 40,000.
type history struct{ days, jobs int }

// The two histories each question is asked over. The short one reaches past
// every window a caller asks about, eight days at most, so a question held
// to its window reads the same rows of both.
var (
	shortHistory = history{days: 10, jobs: 4_000}   //nolint:gochecknoglobals // a size, read only
	longHistory  = history{days: 100, jobs: 40_000} //nolint:gochecknoglobals // a size, read only
)

// A grown is the two databases one history made, each open through its writer.
type grown struct {
	history
	fleet, machine *Writer
	now            time.Time
}

// grow makes h's databases. Every row is made in the database itself, from a
// range: written one at a time by the writers, the long ledger alone would take
// minutes.
func grow(t *testing.T, h history, now time.Time) grown {
	t.Helper()
	d := paths.Dirs{State: isolate.TempDir(t)}
	fleet, err := OpenFleetWriterOn(t.Context(), d, "acme", spec.DatabaseShare{Threads: 2, Memory: 256 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fleet.Close() })
	machine, err := OpenMachineWriterOn(t.Context(), d, spec.DatabaseShare{Threads: 2, Memory: 256 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machine.Close() })
	for _, in := range []struct {
		w    *Writer
		rows []string
	}{{fleet, fleetRows}, {machine, machineRows}} {
		// The checkpoint leaves both as a database that has run a while is: its
		// rows in the file, each block's least and greatest value known.
		for _, q := range append(slices.Clone(in.rows), `CHECKPOINT`) {
			q = strings.NewReplacer("$now", fmt.Sprintf("make_timestamptz(%d)", now.UnixMicro()),
				"$days", strconv.Itoa(h.days), "$jobs", strconv.Itoa(h.jobs)).Replace(q)
			if _, err := in.w.s.db.ExecContext(t.Context(), q); err != nil {
				t.Fatalf("make the history: %v\n%s", err, q)
			}
		}
	}
	return grown{history: h, fleet: fleet, machine: machine, now: now}
}

// fleetRows make a fleet's rows: a day is 1,000 ledger lines, events, calls of
// the model and tool calls, each 50 of them one session's, and 20 sessions, each
// fourth a subagent's. What is over is as the writers leave it: notes taken,
// queue entries done, notices closed, tickets merged; the last few are open.
//
//nolint:gochecknoglobals // statements, read only
var fleetRows = []string{
	`INSERT INTO content (digest, bytes) SELECT sha256(b), b FROM (SELECT encode(` + ledgerPayload + `) AS b FROM range($days * 1000) t(i))`,
	`INSERT INTO ledger (machine, seq, "at", project, agent, action, class, payload_digest, prev_hash, hash)
		SELECT 'box', i + 1, $now - ($days * 1000 - i) * INTERVAL 86400 MILLISECOND, 'acme', 'builder-' || (i % 10), ` + ledgerAction + `,
			'full', unhex(sha256(encode(` + ledgerPayload + `))), unhex(sha256('prev')), unhex(sha256('l' || i)) FROM range($days * 1000) t(i)`,
	`INSERT INTO events (id, "at", session_id, project, agent, kind, src, machine, fields)
		SELECT 'e' || lpad(i::VARCHAR, 9, '0'), $now - ($days * 1000 - i) * INTERVAL 86400 MILLISECOND, 's' || (i // 50), 'acme', 'builder-' || (i // 50 % 10),
			CASE WHEN i % 50 = 0 THEN 'session.start' WHEN i % 50 = 49 THEN 'session.end' WHEN i % 10 = 1 THEN 'turn.start' WHEN i % 10 = 2 THEN 'turn.end'
				WHEN i % 10 = 3 THEN 'guard.decision' WHEN i % 10 = 4 THEN 'forge.call' WHEN i % 2 = 0 THEN 'tool.before' ELSE 'tool.after' END,
			'hook', 'box', json_object('why', 'w' || i) FROM range($days * 1000) t(i)`,
	`INSERT INTO sources (id, machine, kind, dev, ino, head_len, head_sum, path, "offset", size, first_read_at, last_read_at)
		SELECT i + 1, 'box', 'transcript', 1, i + 1, 0, unhex(repeat('00', 32)), '/t/' || i, 100, 100, $now, $now FROM range($days * 20) t(i)`,
	`INSERT INTO checkpoints (source_id, format, state, state_sum) SELECT i + 1, 1, 'x', 'x' FROM range($days * 20) t(i)`,
	`INSERT INTO sessions (id, machine, kind, parent_session_id, project, agent, started_at, ended_at, source_id)
		SELECT 's' || i, 'box', CASE WHEN i % 4 = 3 THEN 'subagent' ELSE 'main' END, CASE WHEN i % 4 = 3 THEN 's' || (i - 1) END, 'acme', 'builder-' || (i % 10),
			$now - ($days * 20 - i) * INTERVAL 72 MINUTE, CASE WHEN i < $days * 20 - 5 THEN $now - ($days * 20 - i - 1) * INTERVAL 72 MINUTE END, i + 1
		FROM range($days * 20) t(i)`,
	`INSERT INTO steps (id, session_id, seq, started_at, source_id, at_offset)
		SELECT 'p' || i, 's' || (i // 5), i % 5, $now - ($days * 100 - i) * INTERVAL 864 SECOND, i // 5 + 1, i % 5 FROM range($days * 100) t(i)`,
	`INSERT INTO api_calls (id, session_id, seq, "at", model, tokens_in, tokens_out, cache_read, cache_write, machine, source_id, at_offset)
		SELECT 'c' || i, 's' || (i // 50), i % 50, $now - ($days * 1000 - i) * INTERVAL 86400 MILLISECOND, 'm', 10, 10, 10, 10, 'box', i // 50 + 1, i % 50
		FROM range($days * 1000) t(i)`,
	`INSERT INTO tool_calls (id, api_call_id, session_id, "at", tool, ok, result_bytes, spawned_session_id, source_id, at_offset)
		SELECT 'a' || i, 'c' || i, 's' || (i // 50), $now - ($days * 1000 - i) * INTERVAL 86400 MILLISECOND, 'Bash', true, 100,
			CASE WHEN i % 200 = 149 THEN 's' || (i // 50 + 1) END, i // 50 + 1, i % 50 FROM range($days * 1000) t(i)`,
	`INSERT INTO messages (action_id, from_session_id, to_session_id, delivered_at, bytes)
		SELECT 'a' || (i * 20), 's' || (i * 20 // 50), 's' || (i * 20 // 50), $now - ($days * 50 - i) * INTERVAL 1728 SECOND, 10 FROM range($days * 50) t(i)`,
	`INSERT INTO received (source_id, at_offset, seq, session_id, "at", line_bytes)
		SELECT i // 5 + 1, i % 5, 0, 's' || (i // 5), $now - ($days * 100 - i) * INTERVAL 864 SECOND, 10 FROM range($days * 100) t(i)`,
	`INSERT INTO compactions (source_id, at_offset, session_id, "at") SELECT i + 1, 0, 's' || i, $now FROM range($days * 20) t(i)`,
	`INSERT INTO starts (source_id, at_offset, "at") SELECT i + 1, 0, $now FROM range($days * 20) t(i)`,
	`INSERT INTO backgrounds (action_id, kind, "at", status, source_id, at_offset) SELECT 'a' || (i * 50), 'shell', $now, 'done', i + 1, 0 FROM range($days * 20) t(i)`,
	`INSERT INTO work (session_id, how, from_at, to_at, ticket, source_id, at_offset)
		SELECT 's' || i, 'dispatch', $now - ($days * 20 - i) * INTERVAL 72 MINUTE, NULL, 't' || (i // 2), i + 1, 0 FROM range($days * 20) t(i) WHERE i % 4 <> 3`,
	`INSERT INTO now_work (session_id, project, agent, from_at, ticket, source_id, at_offset)
		SELECT 's' || i, 'acme', 'builder-' || (i % 10), $now - ($days * 20 - i) * INTERVAL 72 MINUTE, 't' || (i // 2), i + 1, 1 FROM range($days * 20) t(i) WHERE i % 4 <> 3`,
	`INSERT INTO outcomes (ticket, "at", kind, machine, source_id, at_offset)
		SELECT 't' || i, $now - ($days * 10 - i) * INTERVAL 144 MINUTE, 'merged', 'box', 1, i FROM range($days * 10 - 5) t(i)`,
	`INSERT INTO inbox (project, machine, agent, id, from_agent, text, seq, "at", handed_at, taken_at)
		SELECT 'acme', 'box', 'builder-' || (i % 10), 'n' || i, 'hub', 'read /notes/' || i || '.md', i, $now - ($days * 50 - i) * INTERVAL 1728 SECOND,
			$now - ($days * 50 - i) * INTERVAL 1728 SECOND, CASE WHEN i < $days * 50 - 10 THEN $now - ($days * 50 - i) * INTERVAL 1728 SECOND END
		FROM range($days * 50) t(i)`,
	`INSERT INTO queue (project, seq, action, agent, state, created_at)
		SELECT 'acme', i, 'start', 'builder-' || (i % 10), CASE WHEN i < $days * 50 - 10 THEN 'done' ELSE 'waiting' END, $now - ($days * 50 - i) * INTERVAL 1728 SECOND
		FROM range($days * 50) t(i)`,
	`INSERT INTO notices (project, ask, step, channel, recipient, kind, agent, line, state, due_at, created_at, attempts)
		SELECT 'acme', 'q' || i, 0, 'ntfy', 'operator', 'ask', 'hub', 'line ' || i, CASE WHEN i < $days * 20 - 10 THEN 'closed' ELSE 'held' END, $now, $now, 0
		FROM range($days * 20) t(i)`,
	`INSERT INTO anchors (machine, anchored_at, seq, hash, anchor_kind, reason)
		SELECT 'box', $now - ($days * 24 - i) * INTERVAL 1 HOUR, i + 1, unhex(sha256('l' || i)), 'none', 'no receipt' FROM range($days * 24) t(i)`,
	`INSERT INTO facts (entity, field, value, source, read_at) SELECT 'agent:' || i, 'f', 'v', 'box', $now FROM range($days * 50) t(i)`,
	`INSERT INTO agent_configs (project, agent, kind, key, body, "at")
		SELECT 'acme', 'builder-' || (i % 10), 'effective', 'v' || (i // 10), '{}', $now - ($days * 20 - i) * INTERVAL 72 MINUTE FROM range($days * 20) t(i)`,
	`INSERT INTO config_starts (project, agent, key, "at") SELECT 'acme', 'builder-' || i, 'v' || ($days * 2 - 1), $now FROM range(10) t(i)`,
	`INSERT INTO instances (project, name, kind, parent, "at")
		SELECT 'acme', 'scout-' || i, 'scout', 'hub', $now - ($days * 20 - i) * INTERVAL 72 MINUTE FROM range($days * 20) t(i)`,
	// What is true now, one row an agent, a timer or a fleet: no longer for a
	// longer history.
	`INSERT INTO bindings (project, agent, session_id, "at") SELECT 'acme', 'builder-' || i, 's' || ($days * 20 - 10 + i), $now FROM range(10) t(i)`,
	`INSERT INTO launches (project, agent, session_id, "at") SELECT 'acme', 'builder-' || i, 's' || ($days * 20 - 10 + i), $now FROM range(10) t(i)`,
	`INSERT INTO agent_state (project, agent, machine, state, launcher, since, seen_at) SELECT 'acme', 'builder-' || i, 'box', 'running', 'tmux', $now, $now FROM range(10) t(i)`,
	`INSERT INTO agent_shown (project, agent, state, state_at) SELECT 'acme', 'builder-' || i, 'idle', $now FROM range(10) t(i)`,
	`INSERT INTO holds (project, agent, held_by, "at") VALUES ('acme', 'builder-1', 'hub', $now)`,
	`INSERT INTO host_timers (project, machine, agent, kind, ref, fires_at, set_at) VALUES ('acme', 'box', 'builder-1', 'wake', 'm1', $now, $now)`,
	`INSERT INTO host_queue (project, machine, agent, waits_for, reason, since) VALUES ('acme', 'box', 'builder-1', 'place', 'the cap', $now)`,
	`INSERT INTO ci_waits (project, agent, repo, run, ref, since, until) VALUES ('acme', 'builder-1', 'r', '1', 'x', $now, $now + INTERVAL 1 HOUR)`,
	`INSERT INTO probe_runs (project, name, last_run_at, code, output, unread, why) VALUES ('acme', 'p', $now, 0, '', 0, '')`,
	`INSERT INTO app_looks (project, looked_at) VALUES ('acme', $now)`,
	`INSERT INTO given_limits (project, name, amount, given_at) VALUES ('acme', 'cap', 1, $now)`,
}

// ledgerAction is line i's action: most of a ledger is what the fleet's loop
// notes, and a hundredth each of the few a person's command asks for.
const ledgerAction = `CASE i % 100 WHEN 0 THEN 'started' WHEN 1 THEN 'resumed' WHEN 2 THEN 'adopted' WHEN 3 THEN 'decision' WHEN 4 THEN 'refused' ELSE 'sent' END`

// ledgerPayload is line i's payload.
const ledgerPayload = `'{"action":"' || ` + ledgerAction + ` || '","schema":2,"seq":' || (i + 1) || '}'`

// machineRows make the machine's rows: its job runs over a week, and a day's
// 1,000 edges, 2 runs of the Engine and the size of 3 databases.
//
//nolint:gochecknoglobals // statements, read only
var machineRows = []string{
	`INSERT INTO job_runs (machine, job, slot, started_at, queued_at, ended_at, exit, project, agent, kind, priority, command, rss_peak, tree, proves)
		SELECT 'box', 'job-' || (i % 8), 0, $now - ($jobs - i) * INTERVAL (600000000 // $jobs) MILLISECOND, $now - ($jobs - i) * INTERVAL (600000000 // $jobs) MILLISECOND,
			$now - ($jobs - i) * INTERVAL (600000000 // $jobs) MILLISECOND, 0, 'acme', 'builder-' || (i % 10), 'tests', 1, 'go test', 1000, 't' || lpad(i::VARCHAR, 7, '0'), 'push'
		FROM range($jobs) t(i)`,
	`INSERT INTO events (id, "at", kind, src, machine, fields)
		SELECT 'x' || i, $now - ($days * 1000 - i) * INTERVAL 86400 MILLISECOND, 'skein.edge.claude', 'edges', 'box', json_object('ok', true) FROM range($days * 1000) t(i)`,
	`INSERT INTO engine_runs (machine, started_at, started_by, last_seen_at)
		SELECT 'box', $now - ($days * 2 - i) * INTERVAL 12 HOUR, 'hand', $now - ($days * 2 - i) * INTERVAL 12 HOUR FROM range($days * 2) t(i)`,
	`INSERT INTO database_sizes (machine, database, day, measured_at, bytes)
		SELECT 'box', 'fleet-' || (i % 3), $now - ($days - i // 3) * INTERVAL 1 DAY, $now, 1 FROM range($days * 3) t(i)`,
	`INSERT INTO account_windows (machine, account, limit_window, used_pct, since) VALUES ('box', 'one', 'five_hour', 1, $now)`,
	`INSERT INTO machine_room (machine, resource, holder, amount, since) VALUES ('box', 'memory', 'acme/builder-1', 1, $now)`,
	`INSERT INTO projects (name, roster, registered_at) VALUES ('acme', '/acme/skein.toml', $now)`,
	`INSERT INTO engine_fleets (name, roster, env, handed_at) VALUES ('acme', '/acme/skein.toml', '{}', $now)`,
	`INSERT INTO upkeep_settings (database, keep_days, keep_from, sweep_every_ms, edge_ok_days, edge_failed_days, max_bytes, set_at)
		VALUES ('machine', 90, 'unset', 1, 1, 1, 0, $now)`,
}
