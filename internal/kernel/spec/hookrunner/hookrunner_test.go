package hookrunner

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ Runner = (*Fake)(nil)

// okHook is a hook every case scripts to exit 0.
var okHook = Hook{Name: "lint", Argv: []string{"make", "lint"}}

// implementations are every Runner the contract holds: the fake.
var implementations = map[string]func(*testing.T) Case{
	"fake": func(*testing.T) Case {
		return Case{Runner: &Fake{Script: map[string]Result{okHook.Name: {Exit: 0, Stdout: []byte("ok\n")}}}, OK: okHook}
	},
}

// The port's promises, against every implementation.
//
// What it costs when this fails: a hook that could not run, or ran out of
// time, reads as a hook that passed, and the guard it feeds lets a call
// through.
func TestEveryRunnerKeepsTheContract(t *testing.T) {
	for name, factory := range implementations {
		t.Run(name, func(t *testing.T) { Contract(t, factory) })
	}
}

// The fake returns what it was scripted, records each call, and calls a hook
// with no script an error.
func TestTheFakeReturnsScriptedResults(t *testing.T) {
	f := &Fake{Script: map[string]Result{
		"lint":  {Exit: 0, Stdout: []byte("ok\n")},
		"audit": {Exit: 2, Stderr: []byte("held\n"), Elapsed: time.Second},
	}}
	ev := spec.Event{Kind: "PreToolUse", Tool: "Bash", Command: "git push"}
	if r := f.Run(t.Context(), Hook{Name: "audit", Argv: []string{"audit"}}, ev); r.Exit != 2 || string(r.Stderr) != "held\n" || r.Elapsed != time.Second || r.Err != nil {
		t.Errorf("audit: %+v", r)
	}
	if r := f.Run(t.Context(), Hook{Name: "unscripted", Argv: []string{"x"}}, ev); r.Err == nil || r.Exit != -1 {
		t.Errorf("an unscripted hook: %+v", r)
	}
	if c := f.Calls(); len(c) != 2 || c[0].Hook.Name != "audit" || c[0].Event.Command != "git push" || c[1].Hook.Name != "unscripted" {
		t.Errorf("calls: %+v", c)
	}
}

// A run that does not finish ends with its context: the deadline's error,
// exit -1, and no sooner than the deadline.
//
// What it costs when this fails: a hook that hangs holds the tool call
// forever, or one cut short reads as a pass.
func TestARunEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &Fake{Script: map[string]Result{okHook.Name: {}}, Hold: true}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		start := time.Now()
		r := f.Run(ctx, okHook, spec.Event{Kind: "PreToolUse"})
		end := time.Now()
		if !errors.Is(r.Err, context.DeadlineExceeded) || r.Exit != -1 || end.Sub(start) != 5*time.Second {
			t.Errorf("%+v after %s", r, end.Sub(start))
		}
	})
}
