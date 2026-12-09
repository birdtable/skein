package observe

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A deny rule's refusals are counted by rule (#3590).
//
// What it costs when this fails: nobody sees which rule keeps stopping an
// agent, so a rule that needs a why or a change is never found.
func TestDenialsAreCountedByRule(t *testing.T) {
	t.Parallel()
	said := func(kind, rule string) spec.SpoolEvent {
		return spec.SpoolEvent{Kind: kind, Data: map[string]any{"rule": rule}}
	}
	got := denials([]spec.SpoolEvent{
		said(event.GuardDecision, "Bash(b)"), said(event.GuardDecision, "Bash(a)"), said(event.GuardDecision, "Bash(b)"),
		said(event.GuardDecision, ""), said(event.ToolBefore, "Bash(a)"),
	})
	if want := []Denial{{"Bash(a)", 1}, {"Bash(b)", 2}}; !slices.Equal(got, want) {
		t.Errorf("counted %v, want %v", got, want)
	}
}
