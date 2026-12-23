package jobs

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// heldBy is a slot of job name, held by this process for command.
func heldBy(t *testing.T, d paths.Dirs, all map[string]roster.Job, name, command string) *Held {
	t.Helper()
	dir, err := DirOf(d, name, all[name])
	if err != nil {
		t.Fatal(err)
	}
	s := spec(dir, all[name].Slots, "builder-1", 0)
	s.Holder.Job, s.Holder.Command = name, command
	h, err := Acquire(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Release() })
	return h
}

// A skein job started inside a run that holds a slot of the queue it asks for
// says so, and which line to add to machine.toml; doctor says the line too,
// until own names the command or the note is a month old. Once own names it the
// run is told to go bare, with no line to add.
//
// What it costs when this fails: a machine.toml with no own has its push gate
// wrapped as the hook asks, on every push, and nothing says which line ends it.
func TestARunInsideItsOwnQueueNamesTheLineToAdd(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	all := map[string]roster.Job{"check": {Slots: 1, Commands: []string{"Bash(npm run *)"}}}
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	if got := OwnMissing(d, all, now); len(got) != 0 {
		t.Fatalf("before any run doctor said %q", got)
	}
	h := heldBy(t, d, all, "check", "npm run verify -- --all")
	const line = `add own = ["Bash(npm run verify -- --all)"] to [jobs.check] in machine.toml`
	if _, said := Nested(d, all, "check", h.mark(), now); !strings.Contains(said, "inside skein job check -- npm run verify -- --all") || !strings.HasSuffix(said, line) {
		t.Errorf("the run was told %q", said)
	}
	if got := OwnMissing(d, all, now.Add(time.Hour)); len(got) != 1 || !strings.HasPrefix(got[0], "jobs.check: npm run verify -- --all takes its slot itself") || !strings.HasSuffix(got[0], line) {
		t.Errorf("doctor said %q", got)
	}
	if got := OwnMissing(d, all, now.Add(keepOwnNote+time.Hour)); len(got) != 0 {
		t.Errorf("a month on doctor said %q", got)
	}
	named := map[string]roster.Job{"check": {Slots: 1, Commands: all["check"].Commands, Own: []string{"Bash(npm run verify *)"}}}
	if got := OwnMissing(d, named, now.Add(time.Hour)); len(got) != 0 {
		t.Errorf("with the line added doctor said %q", got)
	}
	if _, said := Nested(d, named, "check", h.mark(), now); !strings.Contains(said, "run it bare") || strings.Contains(said, "machine.toml") {
		t.Errorf("with the line added the run was told %q", said)
	}
}

// A shell's -c is kept as its words joined, so no rule is written for it: the
// line says which rule to add, and doctor goes on saying it.
//
// What it costs when this fails: a person adds a rule that names sh and holds
// every script, or one no command matches.
func TestAWrappedShellIsToldWhichRuleToAdd(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	all := map[string]roster.Job{"check": {Slots: 1}}
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	h := heldBy(t, d, all, "check", "sh -c cd x && npm run verify")
	const line = "add to own of [jobs.check] in machine.toml a Bash(...) rule for the command in it that takes the slot"
	if _, said := Nested(d, all, "check", h.mark(), now); !strings.HasSuffix(said, line) {
		t.Errorf("the run was told %q", said)
	}
	if got := OwnMissing(d, all, now); len(got) != 1 || !strings.HasSuffix(got[0], line) {
		t.Errorf("doctor said %q", got)
	}
}

// Nothing is said, and no note kept, of a run inside another queue's slot, as
// a push's gate is, of one whose mark names a run that holds no slot now, and
// of one outside any run. Two jobs of one pool are one queue.
//
// What it costs when this fails: every push is told its gate waits behind
// itself, or a process that outlived its run is taken for one inside it.
func TestARunOutsideItsQueueIsToldNothing(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	all := map[string]roster.Job{"push": {Slots: 1}, "check": {Slots: 1}, "lint": {Slots: 2, Pool: "small"}, "build": {Slots: 2, Pool: "small"}}
	now := time.Now()
	push := heldBy(t, d, all, "push", "git push")
	for name, mark := range map[string]string{
		"another queue":        push.mark(),
		"no run":               "",
		"another holder":       slotMark("push", push.Slot, os.Getpid()+1),
		"another slot":         slotMark("push", push.Slot+1, os.Getpid()),
		"a job that is gone":   slotMark("gone", 0, os.Getpid()),
		"a mark cut short":     "push/0",
		"a mark of words":      "push/a/b",
		"a queue nobody holds": slotMark("check", 0, os.Getpid()),
	} {
		asked := "push"
		if name == "another queue" || name == "a queue nobody holds" {
			asked = "check"
		}
		if in, said := Nested(d, all, asked, mark, now); in != nil || said != "" {
			t.Errorf("%s: given slot %v, told %q", name, in, said)
		}
	}
	if got := OwnMissing(d, all, now); len(got) != 0 {
		t.Errorf("doctor said %q", got)
	}
	lint := heldBy(t, d, all, "lint", "npm run lint")
	if _, said := Nested(d, all, "build", lint.mark(), now); said == "" {
		t.Error("a run inside its pool's own slot was told nothing")
	}
}
