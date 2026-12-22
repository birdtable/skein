package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// growing answers its Command with the next of its answers, the last done.
type growing struct {
	spec.EngineDoor
	answers []spec.EngineApplied
	n       int
}

func (g *growing) Applied(context.Context, string, time.Duration) (spec.EngineApplied, bool, error) {
	g.n++
	return g.answers[g.n-1], g.n == len(g.answers), nil
}

// A start through the Engine says each agent's action that took as it
// lands, before the Command is done, each once: the done answer then
// leaves them out, so the closing words say none again, and keeps a
// refusal, a queue and the closing words for the end, where they are
// counted.
//
// What it costs when this fails: skein start prints its agents' lines only
// once the last one landed, or says hub started twice.
func TestEachAgentsLineIsSaidAsItLands(t *testing.T) { //nolint:paralleltest // capture swaps the console
	hub := spec.EngineAction{Action: "start hub", Outcome: spec.EngineActionDone}
	lead := spec.EngineAction{Action: "start lead", Outcome: spec.EngineActionDone, Reason: "resumed its conversation"}
	e2e := spec.EngineAction{Action: "queued e2e", Outcome: spec.EngineActionRefused}
	ends := spec.EngineAction{Action: closingMark + "done", Outcome: spec.EngineActionDone}
	g := &growing{answers: []spec.EngineApplied{{}, {Actions: []spec.EngineAction{hub}}, {Actions: []spec.EngineAction{hub, lead, e2e, ends}}}}
	d := sayingLanded(g)
	var lines []string
	var last spec.EngineApplied
	for done := false; !done; {
		out, _ := capture(t, func() int {
			var err error
			last, done, err = d.Applied(t.Context(), "c1", 0)
			if err != nil {
				t.Fatal(err)
			}
			return 0
		})
		lines = append(lines, strings.TrimSpace(out))
	}
	want := []string{"", "start hub", "start lead: resumed its conversation"}
	if len(lines) != 3 || lines[0] != want[0] || !strings.Contains(lines[1], want[1]) || strings.Contains(lines[2], "start hub") || !strings.Contains(lines[2], want[2]) {
		t.Errorf("said, answer by answer: %q, want %q", lines, want)
	}
	if len(last.Actions) != 2 || last.Actions[0] != e2e || last.Actions[1] != ends {
		t.Errorf("left for the closing words: %+v, want the queue and the closing words", last.Actions)
	}
	if sayingLanded(nil) != nil {
		t.Error("no door wrapped is a door")
	}
}

// A start's --json result of an agent is the last thing that came of it,
// though an earlier one was left for the closing words.
//
// What it costs when this fails: a script reads that an agent is queued
// after it started.
func TestALandedAgentKeepsItsLastResult(t *testing.T) { //nolint:paralleltest // capture swaps the console
	was := ui.Outcomes
	t.Cleanup(func() { ui.Outcomes = was })
	ui.Outcomes = nil
	queued := spec.EngineAction{Action: "queued hub", Agent: "hub", Outcome: spec.EngineActionRefused, Reason: "the cap"}
	started := spec.EngineAction{Action: "started hub", Agent: "hub", Outcome: spec.EngineActionDone}
	d := sayingLanded(&growing{answers: []spec.EngineApplied{{Actions: []spec.EngineAction{queued}}, {Actions: []spec.EngineAction{queued, started}}}})
	capture(t, func() int {
		for done := false; !done; {
			var a spec.EngineApplied
			if a, done, _ = d.Applied(t.Context(), "c1", 0); done {
				return endedAs(a)
			}
		}
		return 0
	})
	if len(ui.Outcomes) != 1 || ui.Outcomes[0].Result != ui.ResultStarted {
		t.Errorf("hub came to %+v, want started", ui.Outcomes)
	}
}
