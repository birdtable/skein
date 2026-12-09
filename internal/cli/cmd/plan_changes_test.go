package cmd

import (
	"cmp"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// TestPlanPrintsARunningAgentsChangedModel drives the changed-model printer through
// the plan command: a running builder whose start recorded another model
// than the roster's now is one line, its key, its old and new value and
// that it applies at its next start, and plan ends failed; before the
// start's config differs there is no such line, and hub, which does not
// run, has none.
//
// What it costs when this fails: plan shows nothing of a roster edit under
// a running fleet, and the steward reads each change back by hand.
func TestPlanPrintsARunningAgentsChangedModel(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "busy"})
	tr, code := loadTree(envDirs(t), p.file)
	if tr == nil {
		t.Fatal(code)
	}
	now, err := tr.Resolve("builder")
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Record(t.Context(), envDirs(t), now); err != nil {
		t.Fatal(err)
	}
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if strings.Contains(out, "builder: model") {
		t.Fatalf("a builder started with the roster's config has a changed key:\n%s", out)
	}
	was := now
	was.Model, was.Hash = "vendor-a", "0123456789ab"
	if err := config.Record(t.Context(), envDirs(t), was); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	want := "builder: model vendor-a -> " + cmp.Or(now.Model, "unset") + ", applies at its next start"
	if !strings.Contains(out, want) || code != ending.Code(ending.Failed) {
		t.Errorf("exit %d, want %d and %q:\n%s", code, ending.Code(ending.Failed), want, out)
	}
	if strings.Contains(out, "hub: model") {
		t.Errorf("hub, which does not run, has a line:\n%s", out)
	}
}
