package formation

// [record]: what the record does beyond keeping what happened.

import "github.com/birdtable/skein/internal/kernel/retain"

// Record is [record]. Its classes and retention were removed in v0.4.0:
// nothing kept or dropped content by them (keyclass's removed list).
type Record struct {
	// Anchor is where the head of the fleet's chain is sent, and how often;
	// nil sends it nowhere.
	Anchor *Anchoring `toml:"anchor" json:"anchor,omitempty"`
	// KeepDays is how many days the fleet's database keeps a session's
	// detail; nil leaves it to machine.toml's [store] keep_days.
	KeepDays *int `toml:"keep_days" json:"keep_days,omitempty"`
	// EdgeOKDays and EdgeFailedDays are how many days the fleet's database
	// keeps the rows of skein's successful and failed outside calls; nil
	// leaves each to machine.toml's [store].
	EdgeOKDays     *int `toml:"edge_ok_days" json:"edge_ok_days,omitempty"`
	EdgeFailedDays *int `toml:"edge_failed_days" json:"edge_failed_days,omitempty"`
}

// EdgeDays is [record] edge_ok_days and edge_failed_days, each nil where the
// roster does not set it.
func (f *Formation) EdgeDays() (ok, failed *int) {
	if f == nil || f.Record == nil {
		return nil, nil
	}
	return f.Record.EdgeOKDays, f.Record.EdgeFailedDays
}

// KeepDays is [record] keep_days, and whether the roster sets it: where it
// does not, machine.toml's [store] keep_days is the fleet's.
func (f *Formation) KeepDays() (int, bool) {
	if f == nil || f.Record == nil || f.Record.KeepDays == nil {
		return 0, false
	}
	return *f.Record.KeepDays, true
}

// checkRecord is what is wrong with [record].
func (f *Formation) checkRecord() []error {
	if f.Record == nil {
		return nil
	}
	var errs []error
	bad := func(key, format string, a ...any) {
		errs = append(errs, f.errAt(f.line(key), "[record] "+format, a...))
	}
	if n := f.Record.KeepDays; n != nil {
		if err := retain.CheckKeep("keep_days", *n); err != nil {
			bad("record.keep_days", "%v", err)
		}
	}
	for key, n := range map[string]*int{"edge_ok_days": f.Record.EdgeOKDays, "edge_failed_days": f.Record.EdgeFailedDays} {
		if n != nil {
			if err := retain.CheckKeep(key, *n); err != nil {
				bad("record."+key, "%v", err)
			}
		}
	}
	f.checkAnchor(bad)
	return errs
}

// Version is the version of the file the formation was read from, as a
// sweep's ledger line names it.
func (f *Formation) Version() string { return retain.Version(f.source) }
