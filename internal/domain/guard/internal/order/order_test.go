package order

import (
	"fmt"
	"slices"
	"testing"
)

// check is what is wrong with registered, the guards in the order a caller
// registers them: a slot the table does not name, one twice, or one before a
// slot that 9.2 puts ahead of it. A caller may leave a slot out (scope is
// empty), never move one.
func check(registered []string) error {
	last := -1
	seen := map[string]bool{}
	for _, g := range registered {
		i := slices.Index(slots, g)
		switch {
		case i < 0:
			return fmt.Errorf("%q is not a slot of 9.2's order", g)
		case seen[g]:
			return fmt.Errorf("%q is registered twice", g)
		case i < last:
			return fmt.Errorf("%q is registered after %q, and 9.2 puts it first", g, slots[last])
		}
		seen[g], last = true, i
	}
	return nil
}

// R9 and 9.2: the guards of a tool call run in one fixed order, six slots,
// and a table holds it. The table itself is held first: six slots, the names
// 9.2 gives, none twice.
//
// What it costs when this fails: a guard slips in ahead of the one that
// should hold the call first, and an irreversible tag is asked about before
// it is refused, or the recorder writes a call a guard went on to deny.
func TestTheToolCallGuardsRunInNinePointTwosOrder(t *testing.T) {
	want := []string{"protected-paths", "scope", "irreversible-tags", "ask", "team-hooks", "recorder"}
	if !slices.Equal(slots, want) {
		t.Fatalf("the slots are %v, 9.2 fixes %v", slots, want)
	}
	if err := check(slots); err != nil {
		t.Errorf("all six slots in order: %v", err)
	}
	for _, c := range []struct {
		name       string
		registered []string
		faulted    bool
	}{
		{"every slot, in order", slots, false},
		{"scope left empty", []string{"protected-paths", "irreversible-tags", "ask", "team-hooks", "recorder"}, false},
		{"none registered", nil, false},
		{"irreversible and ask swapped", []string{"protected-paths", "scope", "ask", "irreversible-tags", "team-hooks", "recorder"}, true},
		{"the recorder first", []string{"recorder", "protected-paths"}, true},
		{"a seventh slot", append(slices.Clone(slots), "audit"), true},
		{"a slot in the middle that 9.2 does not name", []string{"protected-paths", "audit", "ask"}, true},
		{"a slot twice", []string{"protected-paths", "ask", "ask"}, true},
	} {
		if err := check(c.registered); (err != nil) != c.faulted {
			t.Errorf("%s: %v, faulted should be %v", c.name, err, c.faulted)
		}
	}
}

// A guard for the runner's test, of whichever slot its type names: it says
// stop when told to.
type guard struct{ stop bool }

func (g guard) Check(string) Verdict { return Verdict{Stop: g.stop, Reason: "held"} }

type (
	protectedPaths struct{ guard }
	scope          struct{ guard }
	irreversible   struct{ guard }
	ask            struct{ guard }
	teamHooks      struct{ guard }
	recorder       struct{ guard }
)

func (protectedPaths) ProtectedPathsSlot() {}
func (scope) ScopeSlot()                   {}
func (irreversible) IrreversibleTagsSlot() {}
func (ask) AskSlot()                       {}
func (teamHooks) TeamHooksSlot()           {}
func (recorder) RecorderSlot()             {}

// The runner follows the table: every filled slot asked in 9.2's order, an
// empty one skipped, and the run ended by the first guard that stops the
// call, so nothing after it, the recorder least of all, sees it.
//
// What it costs when this fails: the table says one order and the guards run
// in another, and the order test holds a table nothing follows.
func TestTheRunnerFollowsTheTable(t *testing.T) {
	names := func(steps []Step) []string {
		var out []string
		for _, s := range steps {
			out = append(out, s.Slot)
		}
		return out
	}
	all := Slots[string]{protectedPaths{}, scope{}, irreversible{}, ask{}, teamHooks{}, recorder{}}
	v, steps := all.Run("git status")
	if v.Stop || !slices.Equal(names(steps), slots) {
		t.Errorf("every slot filled: %v asked %v, want %v", v, names(steps), slots)
	}
	if err := check(names(steps)); err != nil {
		t.Errorf("the runner's order: %v", err)
	}
	empty := Slots[string]{IrreversibleTags: irreversible{}, Ask: ask{}, Recorder: recorder{}}
	if _, steps := empty.Run(""); !slices.Equal(names(steps), []string{SlotIrreversibleTags, SlotAsk, SlotRecorder}) {
		t.Errorf("empty slots: asked %v", names(steps))
	}
	held := all
	held.IrreversibleTags = irreversible{guard{stop: true}}
	held.Ask = ask{guard{stop: true}}
	v, steps = held.Run("git push")
	if !v.Stop || v.Reason != "held" || !slices.Equal(names(steps), []string{SlotProtectedPaths, SlotScope, SlotIrreversibleTags}) {
		t.Errorf("held at irreversible tags: %v asked %v", v, names(steps))
	}
	if v, steps := (Slots[string]{}).Run(""); v.Stop || steps != nil {
		t.Errorf("no guards: %v %v", v, steps)
	}
}
