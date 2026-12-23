package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An apply the worker ended on its closing words prints what the command's
// own apply prints: a queue those words count ("1 queued") is not warned
// of again, where a refusal still is, and without the words a queue is.
//
// What it costs when this fails: up through the Engine prints a warning
// the command's own round never did, for an agent its plan already showed
// queued.
func TestAQueueTheClosingWordsCountIsNotWarnedAgain(t *testing.T) { //nolint:paralleltest // serial: capture swaps os.Stdout
	queued := spec.EngineAction{Action: "queued builder", Outcome: spec.EngineActionRefused, Reason: "machine cap 0 reached"}
	refused := spec.EngineAction{Action: "refused hub", Outcome: spec.EngineActionRefused, Reason: "the cap"}
	words := spec.EngineAction{Action: closingMark + "stopped", Outcome: spec.EngineActionDone, Reason: "at started 0, 1 queued\nskein fleet start --apply --watch"}
	out, code := capture(t, func() int {
		return applied(spec.EngineApplied{Actions: []spec.EngineAction{queued, refused, words}})
	})
	if code != 0 || strings.Contains(out, "queued builder") || !strings.Contains(out, "refused hub: the cap") || !strings.Contains(out, "at started 0, 1 queued") {
		t.Errorf("with closing words: exit %d, want no warning of the queue, the refusal warned, and the words:\n%s", code, out)
	}
	out, _ = capture(t, func() int { return applied(spec.EngineApplied{Actions: []spec.EngineAction{queued}}) })
	if !strings.Contains(out, "queued builder: machine cap 0 reached") {
		t.Errorf("without closing words, the queue goes unsaid:\n%s", out)
	}
}
