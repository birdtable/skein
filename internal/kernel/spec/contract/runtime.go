// Package contract holds the ports' contract suites: one table of promises
// per port of kernel/spec, which every adapter that fills the port passes
// A second runtime, launcher or store runs the same
// suite as the first, so nothing is promised twice and nothing is promised
// only by the adapter that happens to exist.
package contract

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A RuntimeCase is one runtime made for the suite, with what the suite reads
// of it from outside.
type RuntimeCase struct {
	Runtime spec.Runtime
	// Ran is every program the runtime ran since the case was made, by its
	// command line. A runtime that runs nothing of its own returns nil.
	Ran func() []string
	// Typed is everything typed into a session since the case was made. A
	// runtime with no way to type returns nil.
	Typed func() []string
	// Session is one of the runtime's sessions, for Resume and StandDown.
	Session spec.SessionRef
	// Rewrites is whether the runtime can rewrite a tool's output before the
	// model reads it, as the case knows it from outside the runtime: Unread
	// where the case does not say, and the promise is not checked.
	Rewrites spec.Tri
}

// A RuntimeFactory makes a fresh case for one promise. Its runtime's own
// records hold at least one record that cannot be read, which Sessions
// must keep as unread.
type RuntimeFactory func(t *testing.T) RuntimeCase

// Runtime checks the promises of spec.Runtime against the runtimes factory
// makes, one subtest per promise.
func Runtime(t *testing.T, factory RuntimeFactory) {
	t.Helper()
	for _, p := range []struct {
		name  string
		check func(*testing.T, RuntimeCase)
	}{
		{"Detect reads a version or errors", detects},
		{"Start and Resume build a command and run nothing", builds},
		{"StandDown never types", standsDown},
		{"Sessions keeps an unreadable record as unread", keepsUnread},
		{"the capability set names only known capabilities", declares},
		{"a runtime that can't rewrite a tool's output is told so at plan", warnsUnrewritten},
	} {
		t.Run(p.name, func(t *testing.T) { p.check(t, factory(t)) })
	}
}

// detects: a version that can't be read is an error, never an empty answer.
func detects(t *testing.T, c RuntimeCase) {
	info, err := c.Runtime.Detect(context.Background())
	if err == nil && info.Version == "" {
		t.Errorf("Detect gave no version and no error: %+v", info)
	}
}

// builds: a start and a resume are command lines for a launcher to run, and
// building one runs nothing.
func builds(t *testing.T, c RuntimeCase) {
	sid, err := spec.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	s := spec.StartSpec{Project: "acme", Agent: "builder-2", SessionID: sid, Prompt: "Read your card."}
	before := ran(c)
	start, err := c.Runtime.Start(s)
	if err != nil || len(start.Argv) == 0 {
		t.Errorf("Start: %v, %v, want a command line", start.Argv, err)
	}
	resume, err := c.Runtime.Resume(c.Session, s)
	if err != nil || len(resume.Argv) == 0 {
		t.Errorf("Resume: %v, %v, want a command line", resume.Argv, err)
	}
	if after := ran(c); len(after) != len(before) {
		t.Errorf("building a command ran %q", after[len(before):])
	}
}

// standsDown: the stand-down is asked for, never typed into the session,
// whatever it answers.
func standsDown(t *testing.T, c RuntimeCase) {
	_ = c.Runtime.StandDown(context.Background(), c.Session, "n-1") //nolint:errcheck // any answer, typing is the fault
	if c.Typed == nil {
		return
	}
	if typed := c.Typed(); len(typed) > 0 {
		t.Errorf("StandDown typed %q into the session", typed)
	}
}

// keepsUnread: a record that can't be read is a reading with its error, so
// its session shows as unknown, not as missing.
func keepsUnread(t *testing.T, c RuntimeCase) {
	reads, err := c.Runtime.Sessions(context.Background())
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if !slices.ContainsFunc(reads, func(r spec.SessionRead) bool { return r.Err != nil }) {
		t.Errorf("the unreadable record was dropped: %d readings, none unread", len(reads))
	}
}

// declares: every capability the runtime holds is one spec.Capabilities names, held
// as true: a capability it lacks is absent, never false, so Has and the set
// say the same.
func declares(t *testing.T, c RuntimeCase) {
	caps := c.Runtime.Caps()
	for k, v := range caps {
		if !slices.Contains(spec.Capabilities, k) {
			t.Errorf("Caps holds %q, which is no capability", k)
		}
		if !v {
			t.Errorf("Caps holds %q as false: a capability it lacks is absent", k)
		}
	}
}

// warnsUnrewritten: the runtime holds output-rewrite exactly when it can
// rewrite a tool's output, so plan and doctor say redaction at the tool call
// is off for one that can't, and say nothing of one that can (G-529).
func warnsUnrewritten(t *testing.T, c RuntimeCase) {
	t.Helper()
	if miss := rewriteMiss(c); miss != "" {
		t.Error(miss)
	}
}

// rewriteMiss is how c breaks the output-rewrite promise, "" where it keeps
// it or does not say whether its runtime rewrites.
func rewriteMiss(c RuntimeCase) string {
	if c.Rewrites == spec.Unread {
		return ""
	}
	can := c.Rewrites == spec.Yes
	warning := spec.OutputRewriteOff(c.Runtime.Name(), c.Runtime.Caps())
	switch {
	case !can && warning == "":
		return c.Runtime.Name() + " can't rewrite a tool's output, but holds output-rewrite: plan says nothing, and its redaction is silently off"
	case !can && !strings.Contains(warning, c.Runtime.Name()):
		return "the plan's warning does not name " + c.Runtime.Name() + ": " + warning
	case can && warning != "":
		return c.Runtime.Name() + " rewrites a tool's output, but lacks output-rewrite: " + warning
	}
	return ""
}

// ran is the case's programs run so far.
func ran(c RuntimeCase) []string {
	if c.Ran == nil {
		return nil
	}
	return c.Ran()
}
