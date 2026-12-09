package formation

import "github.com/birdtable/skein/internal/kernel/keyclass"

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
