package hook

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type ctxT = context.Context

// A hook that only records never stops a session: garbage, empty input,
// no SKEIN_* and a spool it can't write all exit 0 with nothing printed.
func TestARecordingHookFailsOpen(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	for _, p := range []string{"", "{not json", strings.Repeat("x", claude.MaxInput+10)} {
		if code := x.run("Stop", "", p); code != 0 || x.out.Len() != 0 {
			t.Errorf("exit %d", code)
		}
	}
	x.d.Record = func(paths.Dirs, spool.Event) error { return os.ErrPermission }
	if code := x.run("PreToolUse", "", bash("ls")); code != 0 || x.out.Len() != 0 {
		t.Errorf("an unwritable spool: exit %d", code)
	}
	// the line every other event leaves is first, and its failed write is dropped
	for _, event := range []string{"PostToolUse", "Stop", "UserPromptSubmit", "Notification"} {
		x.out.Reset()
		if code := x.run(event, "", `{"session_id":"s1","tool_name":"Bash"}`); code != 0 || x.out.Len() != 0 {
			t.Errorf("%s on an unwritable spool: exit %d", event, code)
		}
	}
	x.d.Env = Env{}
	x.events = nil
	if code := x.run("PreToolUse", "", bash("ls")); code != 0 || len(x.events) != 0 {
		t.Error("a session skein did not start was recorded")
	}
	if Run("codex", "Stop", "", x.d) != 0 {
		t.Error("another runtime")
	}
	if e := EnvFrom(func(k string) string {
		return map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "hub", "CLAUDE_PID": "-3", "SKEIN_CONFIG": "abc"}[k]
	}); !e.Skein() || e.PID != 0 || e.Config != "abc" {
		t.Errorf("%+v", e)
	}
}

// The real record and binding writers, through Machine's seams: an event is
// kept for the engine.
func TestTheMachinesDepsKeepTheEvent(t *testing.T) { //nolint:paralleltest // serial: sets ReadEvent
	t.Cleanup(func(old func(io.Reader) (spec.Event, error)) func() { return func() { ReadEvent = old } }(ReadEvent))
	ReadEvent = claude.ReadEvent
	d := Machine(paths.Dirs{State: t.TempDir()}) // the run's folders, as the hook command reads them at its start
	d.Env = Env{Project: "acme", Agent: "builder-2"}
	d.In = strings.NewReader(`{"tool_name":"Read","tool_input":{"file_path":"/w/a.go"}}`)
	d.Out = &strings.Builder{}
	if Run("claude", "PreToolUse", "", d) != 0 {
		t.Fatal("exit")
	}
	var kept []spec.SpoolEvent
	if err := unsent.TakeIn(d.Dirs.State, func(e spec.SpoolEvent) error { kept = append(kept, e); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0].Data["target"] != "/w/a.go" {
		t.Errorf("%+v", kept)
	}
	if b := d.Branch(context.Background(), t.TempDir()); b != "" {
		t.Errorf("a folder with no repo has branch %q", b)
	}
	if _, err := LoadProject(d.Dirs, "acme"); err == nil {
		t.Error("a project the registry lacks loaded")
	}
}

// skein's notes reach an agent through FileChanged: the inbox's new lines
// once, as stderr with exit 2, which wakes Claude; another file, or an
// inbox read already, is exit 0.
//
// What it costs when this fails: a lead is never told its builder stalled,
// or is told the same thing at every file change all night.
func TestTheInboxWakesTheAgentOnce(t *testing.T) {
	x := newFixture(t, "shop-lead", "building")
	path, _ := inbox.Path(x.d.Dirs, "acme", "shop-lead")
	if err := inbox.Post(x.d.Dirs, "acme", "shop-lead", inbox.Note{ID: "1", At: at, From: "builder-2", Text: "builder-2 stalled for 22m"}); err != nil {
		t.Fatal(err)
	}
	payload := `{"hook_event_name":"FileChanged","file_path":` + quote(path) + `,"event":"change"}`
	if code := x.run("FileChanged", "", payload); code != 2 || x.err.String() != "skein note (builder-2, 02:14Z): builder-2 stalled for 22m\n" {
		t.Errorf("exit %d, %q", code, x.err.String())
	}
	if code := x.run("FileChanged", "", payload); code != 0 || x.err.Len() != 0 {
		t.Errorf("a second wake for one note: exit %d", code)
	}
	if code := x.run("FileChanged", "", `{"file_path":"`+filepath.Join(t.TempDir(), ".envrc")+`"}`); code != 0 {
		t.Error("another file woke the agent")
	}
}

// failWriter is stderr gone before the wake is written.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write /dev/stderr: broken pipe") }

// A hook cut off between reading the inbox and writing its wake leaves the
// note held: a wake that failed to write, and a read whose process ended
// before it took anything, both leave it for the next FileChanged, and the
// next start reads it as its first prompt.
//
// What it costs when this fails: a wind-down order is marked delivered and
// never reaches a session that sat idle at its prompt.
func TestAHookCutOffBetweenTheReadAndTheWakeLeavesTheNoteHeld(t *testing.T) {
	x := newFixture(t, "shop-lead", "building")
	path, _ := inbox.Path(x.d.Dirs, "acme", "shop-lead")
	if err := inbox.Post(x.d.Dirs, "acme", "shop-lead", inbox.Note{ID: "1", At: at, From: "hub", Text: "wind down"}); err != nil {
		t.Fatal(err)
	}
	payload := `{"hook_event_name":"FileChanged","file_path":` + quote(path) + `,"event":"change"}`

	// The wake can't be written.
	realErr := x.d.Err
	x.d.Err = failWriter{}
	x.d.In = strings.NewReader(payload)
	Run("claude", "FileChanged", "", x.d)
	x.d.Err = realErr
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "shop-lead"); n != 1 {
		t.Fatalf("a wake that was not written took the note: %d held, want 1", n)
	}

	// The process ends after the read: nothing took the note.
	if _, err := (&Inbox{Dirs: x.d.Dirs}).Wake(x.d.Env, spec.Event{}); err != nil {
		t.Fatal(err)
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "shop-lead"); n != 1 {
		t.Fatalf("a read took the note: %d held, want 1", n)
	}

	// The next start reads it again, as its first prompt.
	if notes, _, err := inbox.Held(x.d.Dirs, "acme", "shop-lead"); err != nil || len(notes) != 1 || notes[0].Text != "wind down" {
		t.Fatalf("the next start reads %+v %v", notes, err)
	}

	// The next FileChanged wakes with it, and then it is taken.
	if code := x.run("FileChanged", "", payload); code != 2 || !strings.Contains(x.err.String(), "wind down") {
		t.Errorf("exit %d, %q", code, x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "shop-lead"); n != 0 {
		t.Errorf("a note whose wake was written is still held: %d", n)
	}
}

// The rate guard lets message_max through to one receiver in ten minutes,
// denies the next with "batch it", counts each receiver apart, forgets
// after the window, and fails open on a count it can't keep.
//
// What it costs when this fails: a lead's context is re-read on every one
// of a builder's forty acks, or a builder can't report at all.
func TestTheRateGuardSaysBatchIt(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	send := func(to string) string {
		x.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_input":{"to":"`+to+`","message":"#41 gated","summary":"gated"}}`)
		return denied(t, x)
	}
	for i := range 4 {
		if r := send("shop-lead"); r != "" {
			t.Fatalf("message %d refused: %s", i+1, r)
		}
	}
	if r := send("shop-lead"); !strings.HasPrefix(r, "batch it: one message per checkpoint") || !strings.Contains(r, "the limit is 4") {
		t.Errorf("the 5th: %q", r)
	}
	if send("e2e") != "" {
		t.Error("another receiver was counted with the first")
	}
	x.d.Now = func() time.Time { return at.Add(11 * time.Minute) }
	if send("shop-lead") != "" {
		t.Error("the window did not pass")
	}
	var sent, denies int
	for _, e := range x.events {
		if e.Kind == spool.MessageSent {
			sent++
		}
		if e.Kind == spool.GuardDecision {
			denies++
		}
	}
	if sent != 7 || denies != 1 {
		t.Errorf("%d sent, %d denies", sent, denies)
	}
	hub := newFixture(t, "hub", "building")
	for range 6 {
		hub.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_input":{"to":"shop-lead","message":"x"}}`)
	}
	if denied(t, hub) != "" {
		t.Error("the default limit of 6 refused the 6th")
	}
	hub.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_input":{"to":"shop-lead","message":"x"}}`)
	if denied(t, hub) == "" {
		t.Error("the default limit let the 7th through")
	}
	dir := filepath.Join(hub.d.Dirs.State, "acme", "agents", "e2e")
	_ = os.MkdirAll(dir, 0o700)
	_ = os.Mkdir(filepath.Join(dir, "sent.json"), 0o700)
	e2e := newFixture(t, "e2e", "building")
	e2e.d.Dirs, e2e.d.Sends = hub.d.Dirs, hooks.SendsUnder(hub.d.Dirs)
	if e2e.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_input":{"to":"hub","message":"x"}}`); denied(t, e2e) != "" {
		t.Error("a count it could not keep refused the message")
	}
	if k := e2e.kinds(); len(k) < 2 || k[1] != spool.GuardUnread {
		t.Errorf("no guard.unread: %v", k)
	}
}
