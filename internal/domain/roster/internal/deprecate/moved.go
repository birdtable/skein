// Package deprecate is the one table of the roster's moved keys: which old
// key moved where. An old key is not read; these are the names a refusal
// knows. It reads nothing.
package deprecate

// A Move is one old key and the key it is now. A key moved into the
// runtime's own block says so with Runtime, and the block is named by the
// runtime the roster uses ([runtime] use), so this package names none. A
// table moved whole says so with Table: Old and New name the tables, and
// [Old.<name>] is now [New.<name>].
type Move struct {
	Old, New string
	Runtime  bool
	Table    bool
}

// Moved is every moved key: the five runtime keys moved into the runtime's
// block, [phases.<name>]'s roles, repos, unattended and ask, moved to
// [states.<name>], and [gate] commands and allow_paths, which
// [rules.irreversible] replaced. A key moved again keeps one row, from its
// first old name to where it is now, so a lookup never chains.
var Moved = []Move{
	{Old: "permission_mode", New: "permission_mode", Runtime: true},
	{Old: "cross_session_inbound", New: "cross_session_inbound", Runtime: true},
	{Old: "remote_control", New: "remote_control", Runtime: true},
	{Old: "chrome", New: "chrome", Runtime: true},
	{Old: "plugins", New: "plugins", Runtime: true},
	{Old: "phases", New: "states", Table: true},
	{Old: "gate.commands", New: "[rules.irreversible] tags"},
	{Old: "gate.allow_paths", New: "[rules.irreversible] allow_paths"},
}

// Lookup is the row of key: ok is false for a key that never moved.
func Lookup(key string) (Move, bool) {
	for _, m := range Moved {
		if m.Old == key {
			return m, true
		}
	}
	return Move{}, false
}

// Refusal is the line a moved table's [Old.<name>] is refused with, naming
// the table it is now; "" for a moved key, whose refusal names its Place.
func (m Move) Refusal(name string) string {
	if !m.Table {
		return ""
	}
	return "[" + m.Old + "." + name + "] is now [" + m.New + "." + name + "]"
}

// Place is where the key is now: in the runtime's block, [runtime.<name>]
// before its key, or at the top level.
func (m Move) Place(runtime string) string {
	if m.Runtime {
		return "[runtime." + runtime + "] " + m.New
	}
	return m.New
}
