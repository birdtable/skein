package formation

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/keyclass"
)

// readBudgets reads [budgets]: a key a version took away is refused, naming
// the version, and a key nothing in this version acts on is a warning check
// names, as is a key skein does not know.
func (f *Formation) readBudgets() error {
	var errs []error
	for _, k := range sortedByLine(f.lines, "budgets", f.Budgets) {
		path := "budgets." + k
		if msg, gone := keyclass.Removed(path); gone {
			errs = append(errs, f.errAt(LineOf(f.lines.keys, path), "%s", msg))
			continue
		}
		if sub, ok := f.Budgets[k].(map[string]any); ok {
			if msg, gone := keyclass.Removed(path + ".mode"); gone && sub["mode"] != nil {
				errs = append(errs, f.errAt(LineOf(f.lines.keys, path+".mode"), "%s", msg))
				continue
			}
		}
		msg, ok := keyclass.Inert(path)
		if !ok {
			msg = path + " is not a key skein knows"
		}
		f.unknown = append(f.unknown, keyclass.Unknown{Line: LineOf(f.lines.keys, path), Msg: msg, Inert: ok})
	}
	return errors.Join(errs...)
}

// inertKeys names, as warnings check prints, each key the file sets that
// this version reads and nothing acts on: the top-level standdown, a
// phase's rollout, and [record]'s classes and retention.
func (f *Formation) inertKeys() {
	warn := func(key, path string) {
		if msg, ok := keyclass.Inert(key); ok {
			f.unknown = append(f.unknown, keyclass.Unknown{Line: f.line(path), Msg: msg, Inert: true})
		}
	}
	if f.Standdown != "" {
		warn("standdown", "standdown")
	}
	for _, name := range sortedByLine(f.lines, "phases", f.Phases) {
		if f.Phases[name].Rollout != nil {
			warn("phases.<name>.rollout", "phases."+name+".rollout")
		}
	}
	if f.Record != nil && len(f.Record.Classes) > 0 {
		warn("record.classes", "record.classes")
	}
	if f.Record != nil && len(f.Record.Retention) > 0 {
		warn("record.retention", "record.retention")
	}
}
