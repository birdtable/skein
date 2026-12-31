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

// openWhile is a program that notes in open whether its databases are kept
// open: Held keeps none so.
type openWhile struct {
	held
	open *bool
}

func (o openWhile) WhileOpen(do func([]spec.HeldDatabase)) {
	*o.open = true
	defer func() { *o.open = false }()
	do(o.held)
}

// closable is a fleet's database that a restore could close wherever open is
// false, and that stop is called in the middle of a sweep of.
type closable struct {
	sweptDB
	open *bool
	stop func()
	t    *testing.T
}

func (c closable) Sweep(ctx context.Context, cutoff time.Time) ([]spec.Swept, error) {
	if !*c.open {
		c.t.Error("rows were deleted from a database a restore could close")
	}
	c.stop()
	return c.sweptDB.Sweep(ctx, cutoff)
}

func (c closable) RecordLine(ctx context.Context, name string, b []byte) error {
	if !*c.open {
		c.t.Error("the ledger line was written to a database a restore could close")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.sweptDB.RecordLine(ctx, name, b)
}

// A scheduled sweep keeps the database open from its delete to its ledger
// line, so a restore waits for the line, and a program that stops in the
// middle still writes it.
//
// What it costs when this fails: a database lost rows and nothing in its
// history says so, nor under which rule.
func TestASweepKeepsItsDatabaseOpenUntilItsLineIsIn(t *testing.T) {
	t.Parallel()
	var lines []ledger.Line
	var cutoffs []time.Time
	open := false
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := closable{lines: &lines, cutoffs: &cutoffs, swept: []spec.Swept{{Table: "events", Deleted: 5}}, open: &open, stop: cancel, t: t}
	k := &Keeper{Host: "box", Say: t.Logf, Rule: func(context.Context, []spec.HeldDatabase, string) (spec.SweepRule, error) {
		return spec.SweepRule{KeepDays: 30, Every: time.Hour}, nil
	}}
	k.Sweep(ctx, openWhile{held: fleetOf(db), open: &open})
	if len(cutoffs) != 1 || len(lines) != 1 {
		t.Errorf("%d sweeps left %d ledger lines, want one of each", len(cutoffs), len(lines))
	}
}
