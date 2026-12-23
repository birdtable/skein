package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// a running agent whose hook has not taken its notes is the one
// status must name as running with notes held, and for how long: on 29 Nov
// the OS dropped the file events its hook wakes on, and an agent
// up and working read to its lead as an agent down with a note waiting.
// Status says "running, 2 notes held for 25m" before each note's own line.
//
// What it costs when this fails: a lead reads a working agent as down, and
// goes round it by a direct message or a needless restart.
func TestStatusNamesARunningAgentsHeldNotes(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	sessions := filepath.Join(home, "sessions")
	hub := filepath.Join(envDirs(t).Data, "acme", "agents", "hub")
	for _, d := range []string{sessions, hub} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sessions, "101.json"), []byte(`{"pid":101,"cwd":`+js(hub)+`,"sessionId":"s-hub","status":"busy","procStart":"a"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	swap(t, &proc.StartOf, func(pid int) (string, error) { return map[int]string{101: "a"}[pid], nil })
	now := time.Now()
	for i, ago := range []time.Duration{25 * time.Minute, 12 * time.Minute} {
		if err := inbox.Post(t.Context(), envDirs(t), "acme", "hub", inbox.Note{ID: "send-" + string(rune('1'+i)), At: now.Add(-ago), From: "shop-lead", Text: "B-1 is yours"}); err != nil {
			t.Fatal(err)
		}
	}

	out, _ := capture(t, func() int {
		return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml", JSON: true})
	})
	var r StatusReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	for _, a := range r.Agents {
		if a.Name != "hub" {
			continue
		}
		if !strings.Contains(a.Note, "running, 2 notes held for 25m: not yet taken by its hook.") || !strings.Contains(a.Note, "pause it and start it") || !strings.Contains(a.Note, "held: send-1 from shop-lead") {
			t.Errorf("hub runs (%s) with 2 notes held: its note %q does not say so", a.State, a.Note)
		}
		return
	}
	t.Fatalf("no hub in the report:\n%s", out)
}
