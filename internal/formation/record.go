package formation

// [record]: what the record does beyond keeping what happened.

// Record is [record]. Its classes and retention were removed in v0.4.0:
// nothing kept or dropped content by them (keyclass's removed list).
type Record struct {
	// Anchor is where the head of the fleet's chain is sent, and how often;
	// nil sends it nowhere.
	Anchor *Anchoring `toml:"anchor" json:"anchor,omitempty"`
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
	f.checkAnchor(bad)
	return errs
}
