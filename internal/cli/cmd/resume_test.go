package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// One rule decides every start (#126): resume where the agent has
// a conversation, unless it finished (it ended with no stand-down skein
// asked), a /clear changed its session, --fresh was given, or its last
// context is past resume_max. Each reason both ways, through the real start
// and the real plan, with a stop between the two starts.
//
// What it costs when this fails: a parked agent boots cold and spends 23 to
// 84 seconds orienting, or a finished one drags its last ticket's context
// into the next.
func TestAStartAfterAStopResumesOrStartsFreshByOneRule(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	reply := func(in int) string {
		return `{"sessionId":"s","type":"assistant","timestamp":"2026-10-21T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":` +
			strconv.Itoa(in) + `,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n"
	}
	zero, one := 0, 1
	type logged []ledger.Line
	line := func(a string, exit *int) ledger.Line { return ledger.Line{Action: a, Exit: exit} }
	for _, c := range []struct {
		name   string
		ending logged // what the stop logged after the start
		clear  bool
		fresh  bool
		tokens int
		want   string
	}{
		{"a person's stop", logged{line(ledger.Requested, nil), line(ledger.Closed, nil)}, false, false, 1000, "resume: its conversation"},
		{"the idle stand-down or make-room: the same lines", logged{line(ledger.Requested, nil), line(ledger.Closed, nil)}, false, false, 1000, "resume: its conversation"},
		{"it ended itself, exit 0, its pane closed after", logged{line(ledger.Closed, &zero)}, false, false, 1000, "fresh: it ended without a stand-down skein asked"},
		{"a crash, its pane closed by the watch after exit 1", logged{line(ledger.Closed, &one)}, false, false, 1000, "resume: its conversation"},
		{"a crash closed with no status read", logged{line(ledger.Closed, nil)}, false, false, 1000, "resume: its conversation"},
		{"parked", logged{line(ledger.Parked, nil)}, false, false, 1000, "resume: its conversation"},
		{"a crash: nothing closed it", nil, false, false, 1000, "resume: its conversation"},
		{"a /clear changed its session", logged{line(ledger.Requested, nil), line(ledger.Closed, nil)}, true, false, 1000, "fresh: a /clear changed its session"},
		{"start --fresh", logged{line(ledger.Requested, nil), line(ledger.Closed, nil)}, false, true, 1000, "fresh: asked for with --fresh"},
		{"context past resume_max", logged{line(ledger.Requested, nil), line(ledger.Closed, nil)}, false, false, 200000, "fresh: its last context, 200k tokens, is past resume_max, 180k"},
		{"context under resume_max", logged{line(ledger.Requested, nil), line(ledger.Closed, nil)}, false, false, 100000, "resume: its conversation"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := secondStart(t, c.ending, c.clear, c.fresh, reply(c.tokens))
			wantDo := "resume"
			if strings.HasPrefix(c.want, "fresh") {
				wantDo = "start"
			}
			if a.Do != wantDo || !strings.Contains(a.Reason, c.want) {
				t.Errorf("%s: %s %q, want %s with %q", c.name, a.Do, a.Reason, wantDo, c.want)
			}
		})
	}
}

// secondStart starts builder, stops it as ending says the ledger saw it, and
// returns the plan's action for the second start.
func secondStart(t *testing.T, ending []ledger.Line, cleared, fresh bool, transcriptText string) struct{ Do, Reason string } {
	t.Helper()
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("first start: exit %d\n%s", code, out)
	}
	id, err := readLaunched(envDirs(t), "acme", "builder")
	if err != nil || id == "" {
		t.Fatalf("launched %q: %v", id, err)
	}
	tx := transcript.Path(p.claude, wt, id)
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tx, []byte(transcriptText), 0o600); err != nil {
		t.Fatal(err)
	}
	// the stop between the starts: the pane goes, the ledger says how
	hs, _ := p.fake.List(context.Background(), "acme")
	for _, h := range hs {
		_ = p.fake.Close(context.Background(), h, time.Second) //nolint:errcheck // the fake
	}
	for _, l := range ending {
		l.At, l.Project, l.Agent, l.Reason = time.Now(), "acme", "builder", "test"
		_ = ledger.Append(envDirs(t), l)
	}
	if cleared {
		if err := bound.Write(t.Context(), envDirs(t), state.Binding{Schema: bound.Schema, Project: "acme", Agent: "builder", SessionID: id, Source: "clear", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	dryRun(t, true)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", JSON: true, Fresh: fresh}) })
	if code != 0 {
		t.Fatalf("second start: exit %d\n%s", code, out)
	}
	var pl struct {
		Actions []struct{ Do, Reason string }
	}
	if err := json.Unmarshal([]byte(out), &pl); err != nil || len(pl.Actions) != 1 {
		t.Fatalf("plan: %v\n%s", err, out)
	}
	return pl.Actions[0]
}

// A crash looked at late: the process died with exit 1, a stop closes its
// dead pane, and the next start still resumes. A pane that died with exit 0
// was the agent's own end, and the next start is fresh.
//
// What it costs when this fails: a crashed agent whose pane skein closed
// starts fresh and loses its conversation, which a crash is meant to keep.
func TestAClosedDeadPaneResumesAfterACrashAndStartsFreshAfterExitZero(t *testing.T) {
	for _, c := range []struct {
		exit int
		want string
	}{{1, "resume: its conversation"}, {0, "fresh: it ended without a stand-down skein asked"}} {
		p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
		wt := p.worktree(t, "builder")
		dryRun(t, false)
		if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
			t.Fatalf("first start: exit %d\n%s", code, out)
		}
		id, _ := readLaunched(envDirs(t), "acme", "builder")
		tx := transcript.Path(p.claude, wt, id)
		_ = os.MkdirAll(filepath.Dir(tx), 0o700)
		_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
		p.fake.Exit("acme", "builder", c.exit)
		if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder"}) }); code != 0 {
			t.Fatalf("exit %d: stop of the dead pane: %d\n%s", c.exit, code, out)
		}
		dryRun(t, true)
		out, _ := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", JSON: true}) })
		if !strings.Contains(out, c.want) {
			t.Errorf("exit %d: want %q:\n%s", c.exit, c.want, out)
		}
	}
}
