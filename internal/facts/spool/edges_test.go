package spool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// at is a time on the made-up day the record is read.
func edgeAt(hour int) time.Time { return time.Date(2026, 1, 8, hour, 0, 0, 0, time.UTC) }

// The record is the machine scope's edge events in the window: another
// kind, a call before the window and a line torn are not calls, and the
// torn one is said as not read (R5).
//
// What it costs when this fails: a torn day reads as a quiet one.
func TestTheRecordIsTheEdgeEventsInTheWindow(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	dir, err := MachineDir(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ev := func(kind string, ts time.Time, data string) string {
		return `{"v":1,"ts":"` + ts.Format(time.RFC3339) + `","kind":"` + kind + `","src":"edges","data":` + data + "}\n"
	}
	day := ev("skein.edge.launcher/tmux.start", edgeAt(5), `{"adapter":"launcher/tmux","op":"start","start":"`+edgeAt(5).Format(time.RFC3339)+`","duration_ns":1,"outcome":"ok"}`) +
		ev("skein.edge.launcher/tmux.list", edgeAt(6), `{"adapter":"launcher/tmux","op":"list","start":"`+edgeAt(6).Format(time.RFC3339)+`","duration_ns":1,"outcome":"failed","reason":"timeout"}`) +
		ev("hook.Stop", edgeAt(6), `{}`) +
		"{torn\n"
	old := ev("skein.edge.git.fetch", edgeAt(1).Add(-10*24*time.Hour), `{"adapter":"git","op":"fetch","outcome":"ok"}`)
	for name, body := range map[string]string{"2026-01-08.jsonl": day, "2025-12-29.jsonl": old} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	called, unread := Called(d, edgeAt(7).Add(-7*24*time.Hour), edgeAt(7), nil)
	if len(called) != 2 || called[0].Op != "start" || called[1].Reason != "timeout" {
		t.Errorf("the calls: %+v", called)
	}
	if len(unread) != 1 || !strings.Contains(unread[0], "1 lines are not an edge event") {
		t.Errorf("what was not read: %v", unread)
	}
	if none, unread := Called(paths.Dirs{State: isolate.TempDir(t)}, edgeAt(0), edgeAt(7), nil); len(none) != 0 || len(unread) != 0 {
		t.Errorf("an empty record: %v, %v", none, unread)
	}
}
