package perf

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// shippedHooks is the hooks.json this build writes for its plugin, which
// runs skein by a path absolute on the system the test runs on.
func shippedHooks(t *testing.T) []byte {
	t.Helper()
	b, err := claude.HooksJSON(hook.Plugin(filepath.Join(isolate.TempDir(t), "skein")))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// quietAnswer answers a call as the shipped build does where it starts
// nothing of its own.
func quietAnswer(context.Context, string, *CallRuns) error { return nil }

// asked is a call's figures: what the figures of tool read.
func asked(t *testing.T, hooks []byte, answer Answer) []Figure {
	t.Helper()
	figs, err := CallFigures(t.Context(), hooks, SilentTools, answer)
	if err != nil {
		t.Fatal(err)
	}
	return figs
}

// callsLimits is silent.json's limits of the calls' figures alone, the ones
// these tests measure: CheckSilent calls a limit that no figure answers
// broken, and the Engine's CPU, wake-ups, memory and rows are the hosted
// run's to measure.
func callsLimits(t *testing.T) SilentLimits {
	t.Helper()
	all, err := ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	return SilentLimits{SilentCallsPre: all[SilentCallsPre], SilentCallsPost: all[SilentCallsPost]}
}

// The calls' entries are counted from the hooks.json the build writes: a
// tool's PreToolUse handlers whose matcher takes it, and its PostToolUse's.
// The limits in silent.json are what this build starts today, so a build
// that starts more is red and one that starts fewer is held to it as it
// falls.
//
// What it costs when this fails: a process added to every tool call, or to
// Bash's, passes the drain, and each call of every agent waits for it.
func TestTheCallsHoldTodaysProcessesForEachTool(t *testing.T) {
	t.Parallel()
	limits := callsLimits(t)
	figs := asked(t, shippedHooks(t), quietAnswer)
	if broken := CheckSilent(figs, limits); len(broken) != 0 {
		t.Errorf("the shipped hooks break the calls' limits: %q", broken)
	}
	for _, f := range figs {
		if l := limits[f.Name][f.Of].Limit; l == nil || f.Value != *l {
			t.Errorf("%s of %s: %v, and silent.json holds %v: a limit is what today starts, no more", f.Name, f.Of, f.Value, l)
		}
	}
}

// Each regression the calls' figures are held to goes red on its own
// figure and tool alone, and the build as shipped goes green: a second
// plain PreToolUse entry for Bash, a hook that runs a child while it
// answers (through the Engine's runner, or the hook's), and an extra
// PostToolUse entry.
//
// What it costs when this fails: the calls' figures hold nothing, and a
// process each call starts again goes unseen.
func TestEachCallsFigureRedsItsPlantedRegression(t *testing.T) {
	t.Parallel()
	limits := callsLimits(t)
	shipped := shippedHooks(t)
	extra := func(event string) []byte {
		return []byte(strings.Replace(string(shipped), `"`+event+`": [`,
			`"`+event+`": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "/opt/acme/skein", "args": ["hook"], "timeout": 5}]},`, 1))
	}
	childViaSpec := func(ctx context.Context, tool string, run *CallRuns) error {
		if tool == "Bash" {
			_, err := run.Spec(func(context.Context, []string) ([]byte, error) { return nil, nil })(ctx, []string{"git", "status"})
			return err
		}
		return nil
	}
	childViaHook := func(ctx context.Context, tool string, run *CallRuns) error {
		if tool == "Bash" {
			run.Hook(okHook{}).Run(ctx, hookrunner.Hook{Name: "acme", Argv: []string{"/bin/true"}}, spec.Event{Kind: "PreToolUse"})
		}
		return nil
	}
	for _, c := range []struct {
		name   string
		hooks  []byte
		answer Answer
		red    string
	}{
		{"as shipped", shipped, quietAnswer, ""},
		{"a second Pre entry for Bash", extra("PreToolUse"), quietAnswer, "Bash calls_pre: "},
		{"a child through the Engine's runner", shipped, childViaSpec, "Bash calls_pre: "},
		{"a child through the hook's runner", shipped, childViaHook, "Bash calls_pre: "},
		{"an extra Post entry for Bash", extra("PostToolUse"), quietAnswer, "Bash calls_post: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := CheckSilent(asked(t, c.hooks, c.answer), limits)
			switch {
			case c.red == "" && len(got) != 0:
				t.Errorf("the shipped build is red: %q", got)
			case c.red != "" && (len(got) != 1 || !strings.HasPrefix(got[0], c.red)):
				t.Errorf("%s: %q, want the one line %q... alone", c.name, got, c.red)
			}
		})
	}
}

type okHook struct{}

func (okHook) Run(context.Context, hookrunner.Hook, spec.Event) hookrunner.Result {
	return hookrunner.Result{Elapsed: time.Millisecond}
}

// A matcher takes a tool by its whole name, plain names joined by | are each
// an exact match, ^(?!(A|B)$) every tool but those named, none takes every
// tool, and one that does not compile is an error, never an entry not
// counted; a call not answered leaves its Pre figure unread with why and
// holds the Post figure it did read.
//
// What it costs when this fails: a tool whose name only starts like a
// matcher's is counted as another's, or a broken file counts as no entry.
func TestTheEntriesReadAMatcherAsClaudeDoes(t *testing.T) {
	t.Parallel()
	file := []byte(`{"hooks": {"PreToolUse": [
	  {"hooks": [{}]},
	  {"matcher": "Bash|Edit", "hooks": [{}, {}]},
	  {"matcher": "Re", "hooks": [{}]},
	  {"matcher": "^(?!(Bash|Re)$)", "hooks": [{}]}]}}`)
	for tool, want := range map[string]int{"Bash": 3, "Edit": 4, "Read": 2, "Re": 2, "Bashful": 2} {
		if got, err := HookEntries(file, "PreToolUse", tool); err != nil || got != want {
			t.Errorf("%s: %d, %v, want %d", tool, got, err, want)
		}
	}
	if _, err := HookEntries([]byte(`{"hooks": {"PreToolUse": [{"matcher": "(", "hooks": [{}]}]}}`), "PreToolUse", "Bash"); err == nil {
		t.Error("a matcher that does not compile counted no entry, and no error")
	}
	figs := asked(t, shippedHooks(t), func(context.Context, string, *CallRuns) error { return errors.New("no answer") })
	if f := figureOf(figs, SilentCallsPre, "Bash"); f.Read || f.Unread == "" {
		t.Errorf("a call not answered: %+v, want its Pre figure unread with why", f)
	}
	if f := figureOf(figs, SilentCallsPost, "Bash"); !f.Read {
		t.Errorf("a call not answered: %+v, want the Post figure it read", f)
	}
}
