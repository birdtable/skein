package main

import (
	"errors"
	"fmt"
	"time"

	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/registry"
)

// sweepRule is a fleet's rule for its database's detail, read as the Engine
// asks: its skein.toml's [record] keep_days, else machine.toml's [store]
// keep_days, else retain's default; machine.toml's sweep_every and
// note_keep_days. Each names the file's version that set it.
func sweepRule(d paths.Dirs) func(fleet string) (spec.SweepRule, error) {
	return func(fleet string) (spec.SweepRule, error) {
		rule := spec.SweepRule{KeepDays: retain.DefaultKeepDays, From: "the default", Every: retain.DefaultSweepEvery,
			NoteKeepDays: retain.DefaultNoteKeepDays}
		path, err := machine.ConfigPath(d)
		if err != nil {
			return rule, err
		}
		c, err := machine.ReadConfig(path)
		switch {
		case errors.Is(err, machine.ErrNoConfig):
		case err != nil:
			return rule, err
		default:
			rule.Every, rule.NoteKeepDays = c.SweepEvery(), c.NoteKeepDays()
			if c.Store.KeepDays != nil {
				rule.KeepDays, rule.From = c.KeepDays(), "machine.toml [store] keep_days"
				if rule.Config, err = machine.ConfigVersion(path); err != nil {
					return rule, err
				}
			}
		}
		e, ok, err := registry.Lookup(d, fleet)
		if err != nil || !ok {
			return rule, err
		}
		f, err := formation.Load(d, e.File)
		if err != nil {
			return rule, fmt.Errorf("%s's skein.toml: %w", fleet, err)
		}
		if n, set := f.KeepDays(); set {
			rule.KeepDays, rule.From, rule.Config = n, "skein.toml [record] keep_days", f.Version()
		}
		return rule, nil
	}
}

// The compaction after a sweep: a quarter of the file free, the writer
// held for its replay and swap within the slow-statement line (250 ms) with
// room to spare, and a replay no longer than that hold takes.
const (
	compactMinFree   = 0.25
	compactHold      = 150 * time.Millisecond
	compactMaxReplay = 2000
)

// compactRule is the rule a database whose sweep deleted rows is compacted
// under, the free space read on the state volume the databases are on.
func compactRule(d paths.Dirs) spec.CompactRule {
	return spec.CompactRule{MinFree: compactMinFree, Hold: compactHold, MaxReplay: compactMaxReplay,
		Disk: func() spec.DiskReading { return osmachine.Disk(d.State) }}
}
