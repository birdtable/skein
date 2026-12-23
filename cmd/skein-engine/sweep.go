package main

import (
	"errors"
	"fmt"
	"time"

	osmachine "github.com/birdtable/skein/internal/adapters/machine"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// sweepRule is a fleet's rule for its database's detail, read as the Engine
// asks: its skein.toml's [record] keep_days, else machine.toml's [store]
// keep_days, else retain's default; machine.toml's sweep_every and
// note_keep_days. Each names the file's version that set it.
func sweepRule(d paths.Dirs) func(fleet string) (spec.SweepRule, error) {
	return func(fleet string) (spec.SweepRule, error) {
		rule := spec.SweepRule{KeepDays: retain.DefaultKeepDays, From: "the default", Every: retain.DefaultSweepEvery,
			NoteKeepDays: retain.DefaultNoteKeepDays, EdgeOKDays: retain.DefaultEdgeOKDays, EdgeFailedDays: retain.DefaultEdgeFailedDays,
			MaxBytes: retain.DefaultFleetMaxBytes}
		if fleet == "" { // the machine's database
			rule.MaxBytes = retain.DefaultMachineMaxBytes
		}
		if err := machineRule(d, fleet, &rule); err != nil {
			return rule, err
		}
		e, ok, err := registry.Lookup(d, fleet)
		if err != nil || !ok {
			return rule, err
		}
		f, err := rostertree.LoadRoster(d, e.File)
		if err != nil {
			return rule, fmt.Errorf("%s's skein.toml: %w", fleet, err)
		}
		if ok, failed := f.EdgeDays(); ok != nil || failed != nil {
			rule.EdgeOKDays, rule.EdgeFailedDays = retain.Days(ok, rule.EdgeOKDays), retain.Days(failed, rule.EdgeFailedDays)
		}
		if n, set := f.KeepDays(); set {
			rule.KeepDays, rule.From, rule.Config = n, "skein.toml [record] keep_days", f.Version()
		}
		return rule, nil
	}
}

// machineRule lays machine.toml's [store] over the defaults in rule, the
// size limit of fleet's database, or the machine's where fleet is ""; a
// machine with no machine.toml keeps them.
func machineRule(d paths.Dirs, fleet string, rule *spec.SweepRule) error {
	path, err := machine.ConfigPath(d)
	if err != nil {
		return err
	}
	c, err := rostertree.ReadMachine(path)
	if errors.Is(err, machine.ErrNoConfig) {
		return nil
	}
	if err != nil {
		return err
	}
	rule.Every, rule.NoteKeepDays = c.SweepEvery(), c.NoteKeepDays()
	rule.EdgeOKDays, rule.EdgeFailedDays = c.EdgeDays()
	rule.MaxBytes = maxBytesOf(c, fleet)
	if c.Store.KeepDays == nil {
		return nil
	}
	rule.KeepDays, rule.From = c.KeepDays(), "machine.toml [store] keep_days"
	rule.Config, err = rostertree.MachineVersion(path)
	return err
}

// maxBytesOf is machine.toml's size limit of fleet's database, or of the
// machine's where fleet is "".
func maxBytesOf(c roster.Machine, fleet string) int64 {
	f, m := c.MaxBytes()
	if fleet == "" {
		return m
	}
	return f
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
