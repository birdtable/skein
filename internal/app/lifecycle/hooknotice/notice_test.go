package hooknotice

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// at is the made-up start the tests run at.
func at() time.Time { return time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC) }

func finds() []spec.HookFinding {
	return []spec.HookFinding{
		{Hook: "pre-commit", Path: ".git/hooks/pre-commit", Kind: spec.HookNeedsProgram, Need: "lefthook"},
		{Hook: "pre-commit", Path: ".git/hooks/pre-commit", Kind: spec.HookNeedsProgram, Need: "lefthook"},
		{Hook: "pre-push", Path: ".git/hooks/pre-push", Kind: spec.HookInterpreter, Need: "python3"},
		{Hook: "post-merge", Path: ".git/hooks/post-merge", Kind: spec.HookNoOp},
	}
}

// fakeInbox keeps each note posted, by agent, or refuses with err.
type fakeInbox struct {
	notes map[string][]spec.InboxNote
	err   error
}

func (f *fakeInbox) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	if f.err != nil {
		return f.err
	}
	f.notes[agent] = append(f.notes[agent], n)
	return nil
}

func (f *fakeInbox) Pending(_, _, agent string) (int, error) { return len(f.notes[agent]), nil }

// A start whose agent's repo has a hook that cannot run for want of a
// program sends the lead one note per hook and program, naming the agent,
// the repo, the hook and the program, and writes its ledger line; a second
// start with the same facts, reading that ledger, sends none. Findings
// that are no missing program send nothing, and a post that fails is not
// recorded, so the next start sends it.
//
// What it costs when this fails: the lead is never told why an agent's
// commits fail, or is told again at every start until the notes are
// ignored.
func TestOnce(t *testing.T) {
	t.Parallel()
	facts := Facts("builder-2", "acme/shop", finds())
	if len(facts) != 2 {
		t.Fatalf("facts %+v, want lefthook's and python3's alone", facts)
	}
	var lines []ledger.Line
	got := map[string][]spec.InboxNote{}
	post := func(_ context.Context, lead string, n spec.InboxNote) error {
		got[lead] = append(got[lead], n)
		return nil
	}
	record := func(_ context.Context, l ledger.Line) error { lines = append(lines, l); return nil }

	sent, err := Tell(t.Context(), "acme", facts, lines, at(), Ports{"lead-a", post, record})
	if err != nil || len(sent) != 2 || len(got["lead-a"]) != 2 || len(lines) != 2 {
		t.Fatalf("the first start: sent %d, posted %d, lines %d, %v; want 2 each", len(sent), len(got["lead-a"]), len(lines), err)
	}
	for _, want := range []string{"builder-2", "acme/shop", "pre-commit", "lefthook", "The start went ahead"} {
		if !strings.Contains(got["lead-a"][0].Text, want) {
			t.Errorf("the note %q names no %q", got["lead-a"][0].Text, want)
		}
	}
	if l := lines[0]; l.Action != Action || l.Project != "acme" || l.Agent != "builder-2" || l.Reason != "acme/shop's pre-commit hook needs lefthook" {
		t.Errorf("the ledger line %+v", l)
	}

	again, err := Tell(t.Context(), "acme", facts, lines, at().Add(time.Hour), Ports{"lead-a", post, record})
	if err != nil || len(again) != 0 || len(got["lead-a"]) != 2 || len(lines) != 2 {
		t.Errorf("the second start: sent %d, posted %d, lines %d, %v; want none", len(again), len(got["lead-a"]), len(lines), err)
	}
	other := Facts("builder-3", "acme/shop", finds()[:1])
	if s, _ := Tell(t.Context(), "acme", other, lines, at(), Ports{"lead-a", post, record}); len(s) != 1 {
		t.Errorf("another agent on the same repo: sent %d, want 1", len(s))
	}

	var fresh []ledger.Line
	refused := func(context.Context, string, spec.InboxNote) error { return errors.New("inbox full") }
	if s, err := Tell(t.Context(), "acme", facts[:1], fresh, at(), Ports{"lead-a", refused, func(_ context.Context, l ledger.Line) error { fresh = append(fresh, l); return nil }}); len(s) != 0 || err == nil || len(fresh) != 0 {
		t.Errorf("a refused post: sent %d, %v, lines %d; want none recorded and the error", len(s), err, len(fresh))
	}
}

// Run reads and appends the real ledger under the state folder and posts
// through the build's inbox: two starts with the same fact post one note
// and write one line.
//
// What it costs when this fails: the once held in the test above is not
// the once a start gets.
func TestRunOnce(t *testing.T) { //nolint:paralleltest // serial: it wires the build's inbox
	in := &fakeInbox{notes: map[string][]spec.InboxNote{}}
	t.Cleanup(spec.RegisterInbox(in))
	d := paths.Dirs{State: isolate.TempDir(t)}
	facts := Facts("builder-2", "acme/shop", finds()[:1])
	for i := range 2 {
		if _, err := Run(context.Background(), d, "acme", "lead-a", facts, at().Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
	}
	lines, _, err := ledger.Read(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(in.notes["lead-a"]) != 1 || len(lines) != 1 {
		t.Errorf("two starts posted %d notes and wrote %d lines, want 1 and 1", len(in.notes["lead-a"]), len(lines))
	}
	in.err = errors.New("inbox full")
	if _, err := Run(context.Background(), d, "acme", "lead-a", Facts("builder-4", "acme/shop", finds()[:1]), at()); err == nil {
		t.Error("a refused post says nothing")
	}
}

// unreadBook is a ledger no engine answers for; added counts what was
// handed to it.
type unreadBook struct{ added *int }

func (b unreadBook) Add(context.Context, paths.Dirs, ledger.Line) error { *b.added++; return nil }

func (unreadBook) Lines(paths.Dirs, string) ([]ledger.Line, int, error) {
	return nil, 0, spec.ErrEngineDown
}

// A ledger that cannot be read sends no note and marks none sent.
//
// What it costs when this fails: a lead is told the same thing at every
// start while the engine is down, or a note never sent is held as sent.
func TestAnUnreadLedgerSendsNothing(t *testing.T) { //nolint:paralleltest // serial: it wires the build's inbox and ledger
	in := &fakeInbox{notes: map[string][]spec.InboxNote{}}
	t.Cleanup(spec.RegisterInbox(in))
	added := 0
	ledger.Use(unreadBook{&added})
	t.Cleanup(func() { ledger.Use(kept) })
	d := paths.Dirs{State: isolate.TempDir(t)}
	sent, err := Run(t.Context(), d, "acme", "lead-a", Facts("builder-2", "acme/shop", finds()[:1]), at())
	if !errors.Is(err, spec.ErrEngineDown) || len(sent) != 0 || len(in.notes) != 0 || added != 0 {
		t.Errorf("sent %d, posted %d, recorded %d, %v; want nothing and the reason", len(sent), len(in.notes), added, err)
	}
}

// starting is agent's start on acme/shop, reporting to lead, at now.
func starting(agent, lead string, now time.Time) Starting {
	return Starting{Project: "acme", Agent: agent, Repo: "acme/shop", Lead: lead, Dir: "/agents/" + agent, Path: "/usr/bin", Now: now}
}

// fakeHooks is a spec.HookReader that finds finds in every folder.
type fakeHooks struct{ finds []spec.HookFinding }

func (f fakeHooks) HookFindings(context.Context, string, string) ([]spec.HookFinding, error) {
	return f.finds, nil
}

// Start reads the agent's hooks through the build's reader and tells the
// lead once: two starts of an agent whose repo's pre-commit hook needs a
// program not on its PATH post one note to its lead; a build that wired no
// reader, or an agent whose lead is the operator, posts none.
//
// What it costs when this fails: a start reads the hooks and the lead is
// still never told, or is told at every start.
func TestStartOnce(t *testing.T) { //nolint:paralleltest // serial: it wires the build's inbox and hook reader
	in := &fakeInbox{notes: map[string][]spec.InboxNote{}}
	t.Cleanup(spec.RegisterInbox(in))
	d := paths.Dirs{State: isolate.TempDir(t)}
	t.Cleanup(spec.RegisterHooks(nil))
	if s, err := Start(context.Background(), d, starting("builder-2", "lead-a", at())); len(s) != 0 || err != nil {
		t.Fatalf("no reader wired: sent %d, %v; want none", len(s), err)
	}
	spec.RegisterHooks(fakeHooks{finds()[:1]})
	if s, _ := Start(context.Background(), d, starting("hub", "operator", at())); len(s) != 0 {
		t.Errorf("an agent reporting to the operator: sent %d, want none, the operator has no inbox", len(s))
	}
	for i := range 2 {
		if _, err := Start(context.Background(), d, starting("builder-2", "lead-a", at().Add(time.Duration(i)*time.Hour))); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
	}
	if n := in.notes["lead-a"]; len(n) != 1 || !strings.Contains(n[0].Text, "lefthook") {
		t.Errorf("two starts posted %+v to the lead, want one note naming lefthook", n)
	}
}

// Starter, the reconcile's teller, is Start for a launched start: the lead of
// a start whose repo's hook needs a program not on its PATH is told once,
// whatever the start's repo, read as its folder.
//
// What it costs when this fails: the fleet's starts launch and no lead is
// told of a hook that cannot run.
func TestStarterTellsTheLead(t *testing.T) { //nolint:paralleltest // serial: it wires the build's inbox and hook reader
	in := &fakeInbox{notes: map[string][]spec.InboxNote{}}
	t.Cleanup(spec.RegisterInbox(in))
	t.Cleanup(spec.RegisterHooks(fakeHooks{finds()[:1]}))
	tell := Starter(paths.Dirs{State: isolate.TempDir(t)})
	s := spec.HookStart{Project: "acme", Agent: "builder-2", Lead: "lead-a", Dir: "/agents/builder-2", Path: "/usr/bin", Now: at()}
	for range 2 {
		if err := tell(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	if n := in.notes["lead-a"]; len(n) != 1 || !strings.Contains(n[0].Text, "lefthook") {
		t.Errorf("two starts posted %+v to the lead, want one note naming lefthook", n)
	}
}
