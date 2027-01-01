//go:build cgo

package perf

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// FillFleet gives the fleet's database at path, which skein made and no
// program holds open, s's history and its last day's events, as if the
// fleet had run that long: its ledger lines follow the ones machine's chain
// holds already, where WriteFleetDB begins a chain of its own. Its first
// agent set itself a check twenty minutes ago, for a second later, and its
// session ran then: a check that came due, and that nobody has to be told.
func FillFleet(ctx context.Context, path string, s FleetDB, machine string) error {
	w, err := store.OpenWriter(ctx, path)
	if err != nil {
		return err
	}
	if err := fill(ctx, w, s, machine); err != nil {
		return errors.Join(err, w.Close())
	}
	if err := w.Close(); err != nil {
		return err
	}
	now := time.Now()
	if _, err = AppendRecentEvents(ctx, path, s, now); err != nil {
		return err
	}
	return dueCheck(ctx, path, s, now.Add(-20*time.Minute))
}

// dueCheck appends the event of a check s's first agent set at, due a second
// after.
func dueCheck(ctx context.Context, path string, s FleetDB, at time.Time) error {
	w, err := store.OpenWriter(ctx, path)
	if err != nil {
		return err
	}
	return errors.Join(w.PutEvents(ctx, []store.EventPut{{Event: spec.SpoolEvent{
		V: 1, ID: "due-check", Project: s.fleet(), Machine: Machine, Agent: s.name(0), Session: "00000000-0000-4000-8000-000000000000", Kind: spec.SpoolToolAfter, Src: hookSrc, TS: at,
		Data: map[string]any{toolKey: "CronCreate", spec.KeyCheck: "due", spec.KeyCheckAt: at.Add(time.Second).UTC().Format(time.RFC3339), spec.KeyCheckPrompt: "read the run"},
	}}}), w.Close())
}

// fill is FillFleet's history, through w.
func fill(ctx context.Context, w *store.Writer, s FleetDB, machine string) error {
	h, err := w.Head(ctx, machine)
	if err != nil {
		return fmt.Errorf("perf: the ledger's head: %w", err)
	}
	c := DBCounts{Ledger: int(h.Seq)}                                                             //nolint:gosec // a made-up ledger's count
	g := gen{r: rand.New(rand.NewPCG(s.Seed, 4982)), s: s, c: &c, prev: h.Hash, machine: machine} //nolint:gosec // a made-up fleet: one seed, one history
	if g.prev == "" {
		g.prev = ledger.Genesis
	}
	for day := range s.Days {
		for a := range s.Agents {
			if err := w.PutEvents(ctx, g.events(day, a)); err != nil {
				return fmt.Errorf("perf: %s's events of day %d: %w", s.name(a), day, err)
			}
			lines, err := g.ledger(day, a)
			if err == nil {
				_, err = w.AppendLines(ctx, lines)
			}
			if err != nil {
				return fmt.Errorf("perf: %s's ledger lines of day %d: %w", s.name(a), day, err)
			}
		}
	}
	return nil
}
