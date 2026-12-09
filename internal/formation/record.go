package formation

// [record]: how much of each kind of content the record keeps, and for how
// long.

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/retain"
)

// Record is [record]. A kind of content with no class, and a class with no
// retention, has none set: what is kept is never deleted by default.
type Record struct {
	// Classes is the class each kind of content is kept at, by the kind's
	// name (ContentKinds).
	Classes map[string]string `toml:"classes" json:"classes,omitempty"`
	// Retention is how long what is kept at a class stays so, by the class's
	// name.
	Retention map[string]Retention `toml:"retention" json:"retention,omitempty"`
	// Anchor is where the head of the fleet's chain is sent, and how often;
	// nil sends it nowhere.
	Anchor *Anchoring `toml:"anchor" json:"anchor,omitempty"`
	// KeepDays is how many days the fleet's database keeps a session's
	// detail; nil leaves it to machine.toml's [store] keep_days.
	KeepDays *int `toml:"keep_days" json:"keep_days,omitempty"`
}

// KeepDays is [record] keep_days, and whether the roster sets it: where it
// does not, machine.toml's [store] keep_days is the fleet's.
func (f *Formation) KeepDays() (int, bool) {
	if f == nil || f.Record == nil || f.Record.KeepDays == nil {
		return 0, false
	}
	return *f.Record.KeepDays, true
}

// A Retention is one class's: after For, a span like 400d or 7y, only Then
// is kept. Both are set, so nothing is dropped by a default.
type Retention struct {
	For string `toml:"for" json:"for"`
	// Then is a class that keeps less than the one it follows, or
	// ThenNothing.
	Then string `toml:"then" json:"then"`
}

// ThenNothing is the then of a retention after which no form of the content
// is kept.
const ThenNothing = "nothing"

// ContentKinds are the kinds of content [record] classes names.
func ContentKinds() []string { return []string{"prompts", "tool_inputs", "transcripts"} }

// checkRecord is what is wrong with [record].
func (f *Formation) checkRecord() []error {
	if f.Record == nil {
		return nil
	}
	var errs []error
	bad := func(key, format string, a ...any) {
		errs = append(errs, f.errAt(f.line(key), "[record] "+format, a...))
	}
	for _, kind := range sortedKeys(f.Record.Classes) {
		key := "record.classes." + kind
		if !slices.Contains(ContentKinds(), kind) {
			bad(key, "classes: %q is not a kind of content: one of %s", kind, strings.Join(ContentKinds(), ", "))
		}
		if err := retain.CheckClass(f.Record.Classes[kind]); err != nil {
			bad(key, "classes.%s: %v", kind, err)
		}
	}
	for _, name := range sortedKeys(f.Record.Retention) {
		key, r := "record.retention."+name, f.Record.Retention[name]
		if err := retain.CheckClass(name); err != nil {
			bad(key, "retention: %v", err)
			continue
		}
		if _, err := retain.ParseSpan(r.For); err != nil {
			bad(key, "retention.%s: for: %v", name, err)
		}
		if then := lessThan(name); !slices.Contains(then, r.Then) {
			bad(key, "retention.%s: then %q does not keep less than %s: one of %s", name, r.Then, name, strings.Join(then, ", "))
		}
	}
	if n := f.Record.KeepDays; n != nil {
		if err := retain.CheckDays("keep_days", *n); err != nil {
			bad("record.keep_days", "%v", err)
		}
	}
	f.checkAnchor(bad)
	return errs
}

// lessThan are the words a then of class may be: each class that keeps less
// than it, and ThenNothing.
func lessThan(class string) []string {
	all := retain.Classes()
	return append(all[slices.Index(all, class)+1:], ThenNothing)
}

// Version is the version of the file the formation was read from, as a
// sweep's ledger line names it.
func (f *Formation) Version() string { return retain.Version(f.source) }
