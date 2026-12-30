package hooks_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// toolAfterLine is the spool line, as written, that a PostToolUse-kind
// payload gives, read by the runtime's parser as the binary reads it.
func toolAfterLine(t *testing.T, payload map[string]any) (event.Event, string) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := claude.ParseEvent(raw)
	if err != nil {
		t.Fatal(err)
	}
	var lines []event.Event
	d := hooks.Deps{Runtime: "claude", Env: hooks.Env{Project: "acme", Agent: "builder-2"},
		Record: func(_ paths.Dirs, e event.Event) error { lines = append(lines, e); return nil }}
	if err := hooks.Record(context.Background(), ev, d); err != nil || len(lines) != 1 {
		t.Fatalf("Record: %v, %d lines", err, len(lines))
	}
	written, err := event.Encode(lines[0])
	if err != nil {
		t.Fatal(err)
	}
	return lines[0], string(written)
}

func post(event string, response any) map[string]any {
	p := map[string]any{"hook_event_name": event, "session_id": "s1", "cwd": "/w", "tool_name": "Read", "tool_use_id": "t1",
		"tool_input": map[string]any{"file_path": "/w/README.md"}}
	if response != nil {
		p["tool_response"] = response
	}
	return p
}

// A finished tool call's line carries the response's size and whether it
// succeeded, and nothing of the response itself.
//
// What it costs when this fails: the spool keeps every file an agent
// read, secrets with it, or the next model call's share of a large result
// cannot be told from a small one's.
func TestToolAfterSizeOnly(t *testing.T) {
	text := strings.Repeat("secret-ish file body. ", 250)[:5000]
	l, written := toolAfterLine(t, post(hooks.EvPostToolUse, text))
	if l.Data["result_bytes"] != 5000 || l.Data["ok"] != true {
		t.Errorf("a 5,000-byte response: result_bytes %v, ok %v", l.Data["result_bytes"], l.Data["ok"])
	}
	if strings.Contains(written, "secret-ish") {
		t.Errorf("the line holds the response's text: %.200s", written)
	}
	for _, c := range []struct {
		name     string
		event    string
		response any
		bytes    int
		ok       bool
	}{
		{"an object response, its JSON's bytes", hooks.EvPostToolUse, map[string]any{"stdout": "hello", "stderr": ""}, len(`{"stderr":"","stdout":"hello"}`), true},
		{"a response that says is_error", hooks.EvPostToolUse, map[string]any{"is_error": true, "content": "boom"}, len(`{"content":"boom","is_error":true}`), false},
		{"a response that says success false", hooks.EvPostToolUse, map[string]any{"success": false}, len(`{"success":false}`), false},
		{"a failure's event, whatever its response", hooks.EvPostToolUseFailure, "partial output", len("partial output"), false},
	} {
		l, written := toolAfterLine(t, post(c.event, c.response))
		if l.Data["result_bytes"] != c.bytes || l.Data["ok"] != c.ok {
			t.Errorf("%s: result_bytes %v, ok %v; want %d, %v", c.name, l.Data["result_bytes"], l.Data["ok"], c.bytes, c.ok)
		}
		if strings.Contains(written, "hello") || strings.Contains(written, "boom") || strings.Contains(written, "partial output") {
			t.Errorf("%s: the line holds the response's text: %s", c.name, written)
		}
	}
}

// A payload with no response, or a null one, records neither a size nor
// ok: the feeder reads both unread, never 0 bytes or a success (R5). A
// failure's own event still says it failed.
//
// What it costs when this fails: every tool call whose response the
// runtime left out reads as an empty success, and the apportioned share
// of the next model call goes to the wrong tool.
func TestToolAfterUnread(t *testing.T) {
	for name, p := range map[string]map[string]any{
		"no response field": post(hooks.EvPostToolUse, nil),
		"a null response":   func() map[string]any { p := post(hooks.EvPostToolUse, nil); p["tool_response"] = nil; return p }(),
	} {
		l, _ := toolAfterLine(t, p)
		if _, ok := l.Data["result_bytes"]; ok {
			t.Errorf("%s: result_bytes is %v, want none", name, l.Data["result_bytes"])
		}
		if _, ok := l.Data["ok"]; ok {
			t.Errorf("%s: ok is %v, want none", name, l.Data["ok"])
		}
		if l.Data["tool"] != "Read" || l.Data["use_id"] != "t1" {
			t.Errorf("%s: the line lost its tool: %v", name, l.Data)
		}
	}
	l, _ := toolAfterLine(t, post(hooks.EvPostToolUseFailure, nil))
	if _, sized := l.Data["result_bytes"]; sized || l.Data["ok"] != false {
		t.Errorf("a failure with no response: %v, want ok false and no size", l.Data)
	}
}

// A one-shot's line keeps its id, fire time and redacted prompt, a
// CronDelete's the id it dropped, and a recurring job's neither (R9).
func TestAScheduledCheckIsKeptOnItsLine(t *testing.T) {
	t.Parallel()
	cron := func(tool string, in, out map[string]any) map[string]any {
		p := post(hooks.EvPostToolUse, out)
		p["tool_name"], p["tool_input"] = tool, in
		return p
	}
	in := map[string]any{"cron": "52 4 24 12 *", "prompt": "read the run", "recurring": false}
	out := map[string]any{"id": "d865be2a", "recurring": false, "nextFireAt": 1798087920000}
	l, _ := toolAfterLine(t, cron("CronCreate", in, out))
	if l.Data["check"] != "d865be2a" || l.Data["check_at"] != "2026-12-24T04:52:00Z" || l.Data["check_prompt"] != "read the run" {
		t.Errorf("a one-shot: %v", l.Data)
	}
	l, _ = toolAfterLine(t, cron("CronDelete", map[string]any{"id": "d865be2a"}, map[string]any{"id": "d865be2a"}))
	if l.Data["check_dropped"] != "d865be2a" || l.Data["check"] != nil {
		t.Errorf("a delete: %v", l.Data)
	}
	out["recurring"] = true
	l, _ = toolAfterLine(t, cron("CronCreate", in, out))
	if l.Data["check"] != nil || l.Data["check_prompt"] != nil {
		t.Errorf("a recurring job: %v", l.Data)
	}
}
