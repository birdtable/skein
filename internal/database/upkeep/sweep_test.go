package upkeep

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each held fleet's database is swept at its keep_days, a ledger line for
// each table naming the rule, and not again before Every has passed.
//
// What it costs when this fails: a fleet is never swept, or is swept every
// minute, or the ledger does not say what went and under which rule.
func TestEachFleetIsSweptAtItsKeepDays(t *testing.T) {
	t.Parallel()
	var lines []ledger.Line
	var cutoffs []time.Time
	db := sweptDB{lines: &lines, cutoffs: &cutoffs, swept: []spec.Swept{{Table: "events", Deleted: 5}, {Table: "steps", Deleted: 1, Waiting: 2}}}
	day := time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
	clock := day
	k := &Keeper{Host: "box", Now: func() time.Time { return clock }, Rule: func(context.Context, []spec.HeldDatabase, string) (spec.SweepRule, error) {
		return spec.SweepRule{KeepDays: 30, From: "machine.toml [store] keep_days", Config: "abc", Every: 24 * time.Hour}, nil
	}}
	sweepOnce(t, k, fleetOf(db))
	if want := []time.Time{day.AddDate(0, 0, -30)}; !slices.Equal(cutoffs, want) {
		t.Fatalf("cut-offs %v, want %v", cutoffs, want)
	}
	if len(lines) != 2 || lines[0].Action != ledger.Swept || lines[0].Config != "abc" ||
		!strings.Contains(lines[0].Reason, "events: 5 rows before 2026-11-09T06:00:00Z deleted, keep_days 30 from machine.toml [store] keep_days") ||
		!strings.Contains(lines[1].Reason, "2 kept, their session has no total yet") {
		t.Errorf("the ledger says %+v", lines)
	}
	last := map[string]time.Time{"acme": day}
	clock = day.Add(23 * time.Hour)
	k.sweepAll(t.Context(), fleetOf(db), last)
	if len(cutoffs) != 1 {
		t.Errorf("swept again 23 hours after, with Every a day: cut-offs %v", cutoffs)
	}
	clock = day.Add(24 * time.Hour)
	k.sweepAll(t.Context(), fleetOf(db), last)
	if len(cutoffs) != 2 || k.Tidying() {
		t.Errorf("a day after: cut-offs %v and tidying %v, want a second sweep, ended", cutoffs, k.Tidying())
	}
}

// A sweep of a fleet whose rule can't be read deletes nothing and says so,
// once.
//
// What it costs when this fails: a skein.toml that no longer parses sweeps
// at a default no one set for that fleet.
func TestASweepWithNoRuleDeletesNothing(t *testing.T) {
	t.Parallel()
	var lines []ledger.Line
	var cutoffs []time.Time
	var told []string
	k := &Keeper{Host: "box", Say: func(format string, a ...any) { told = append(told, format) },
		Rule: func(context.Context, []spec.HeldDatabase, string) (spec.SweepRule, error) {
			return spec.SweepRule{KeepDays: 400}, errors.New("unreadable")
		}}
	db, last := sweptDB{lines: &lines, cutoffs: &cutoffs}, map[string]time.Time{}
	k.sweepAll(t.Context(), fleetOf(db), last)
	k.sweepAll(t.Context(), fleetOf(db), last)
	if len(cutoffs) != 0 || len(told) != 1 {
		t.Errorf("swept %v, told %v", cutoffs, told)
	}
}
