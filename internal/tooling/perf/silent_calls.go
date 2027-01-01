package perf

// The silent budget's processes for each tool call: exact, not sampled. A
// tool call starts one process for each hook entry Claude runs for it, and
// each of those may start children of its own. The entries are read from
// the hooks.json skein writes (the plugin's file), so an entry added to a
// tool is counted the day it is added; the children are counted by a
// Runner at each seam that starts a process, whichever process asks.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// The calls' figures: the processes a PreToolUse starts for one call of a
// tool, which is the call's answer, and the processes a PostToolUse starts
// for it. Each is of a tool, named as the runtime names it.
const (
	SilentCallsPre  = "calls_pre"
	SilentCallsPost = "calls_post"
)

// bashTool is Claude's tool that runs a shell line.
const bashTool = "Bash"

// SilentTools are the tools the calls' figures hold: Bash, which the gate
// and the job slot read, and Read, which stands for every tool with none.
var SilentTools = []string{bashTool, "Read"} //nolint:gochecknoglobals // the tools the budget holds, read only

// The events a call runs hooks on.
const (
	eventPre  = "PreToolUse"
	eventPost = "PostToolUse"
)

// HookEntries is how many hook handlers hooksJSON runs on event for a call
// of tool: each handler of each group whose matcher takes the tool, a
// group with none taking every tool. Claude's matcher is a regular
// expression over the whole tool name, where plain names joined by | are
// each an exact match, and ^(?!(A|B)$) takes every tool but those named,
// a lookahead Go's regexp does not compile, so it is read here by its form.
func HookEntries(hooksJSON []byte, event, tool string) (int, error) {
	var f struct {
		Hooks map[string][]struct {
			Matcher string            `json:"matcher"`
			Hooks   []json.RawMessage `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(hooksJSON, &f); err != nil {
		return 0, fmt.Errorf("perf: hooks.json: %w", err)
	}
	n := 0
	for _, g := range f.Hooks[event] {
		if g.Matcher != "" && g.Matcher != "*" {
			takes, err := MatcherTakes(g.Matcher, tool)
			if err != nil {
				return 0, err
			}
			if !takes {
				continue
			}
		}
		n += len(g.Hooks)
	}
	return n, nil
}

// allBut is a matcher that takes every tool but the names it lists.
var allBut = regexp.MustCompile(`^\^\(\?!\(([A-Za-z0-9_|]+)\)\$\)$`)

// MatcherTakes is whether a hooks.json matcher other than none or "*"
// takes tool, as Claude reads it (HookEntries).
func MatcherTakes(matcher, tool string) (bool, error) {
	if m := allBut.FindStringSubmatch(matcher); m != nil {
		return !slices.Contains(strings.Split(m[1], "|"), tool), nil
	}
	re, err := regexp.Compile("^(?:" + matcher + ")$")
	if err != nil {
		return false, fmt.Errorf("perf: hooks.json matcher %q: %w", matcher, err)
	}
	return re.MatchString(tool), nil
}

// CallRuns counts the processes started at the seams it wraps, for the
// call that is being answered.
type CallRuns struct{ n atomic.Int64 }

// Count is how many processes have been started through c.
func (c *CallRuns) Count() int { return int(c.n.Load()) }

// Spec wraps a launcher-style Runner (the Engine's runner), counting each
// run once it is asked, whether or not it ran well.
func (c *CallRuns) Spec(next spec.Runner) spec.Runner {
	return func(ctx context.Context, argv []string) ([]byte, error) {
		c.n.Add(1)
		return next(ctx, argv)
	}
}

// Hook wraps the team hooks' Runner (the hook's own), counting each run.
func (c *CallRuns) Hook(next hookrunner.Runner) hookrunner.Runner { return countingHook{c, next} }

type countingHook struct {
	c    *CallRuns
	next hookrunner.Runner
}

func (h countingHook) Run(ctx context.Context, hk hookrunner.Hook, e spec.Event) hookrunner.Result {
	h.c.n.Add(1)
	return h.next.Run(ctx, hk, e)
}

// An Answer answers one call of tool with the seams run hands it, as the
// hook and the Engine answer a tool call, and returns when it has.
type Answer func(ctx context.Context, tool string, run *CallRuns) error

// CallFigures is each of tools' two figures: the PreToolUse's entries plus
// the children answer started for one call of it, and the PostToolUse's
// entries. An answer that fails leaves its tool's figures unread, with why,
// never 0 (R5).
func CallFigures(ctx context.Context, hooksJSON []byte, tools []string, answer Answer) ([]Figure, error) {
	var out []Figure
	for _, tool := range tools {
		pre, err := HookEntries(hooksJSON, eventPre, tool)
		if err != nil {
			return nil, err
		}
		post, err := HookEntries(hooksJSON, eventPost, tool)
		if err != nil {
			return nil, err
		}
		var run CallRuns
		if err := answer(ctx, tool, &run); err != nil {
			why := fmt.Sprintf("its call was not answered: %v", err)
			out = append(out, Figure{Name: SilentCallsPre, Of: tool, Unread: why}, Figure{Name: SilentCallsPost, Of: tool, Value: float64(post), Read: true})
			continue
		}
		out = append(out,
			Figure{Name: SilentCallsPre, Of: tool, Value: float64(pre + run.Count()), Read: true},
			Figure{Name: SilentCallsPost, Of: tool, Value: float64(post), Read: true})
	}
	return out, nil
}
