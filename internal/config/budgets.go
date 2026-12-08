package config

// A kind file's budget = { ... } is read past here, as runtime blocks are:
// [budgets] and a kind's budget are facts/roster/read's, read in the
// application layer (app/usage), which this file hands each file to.

// ProjectFile is skein.toml as it was read: shown as a person reads it, and
// its bytes; false where no roster was read.
func (t *Tree) ProjectFile() (show string, raw []byte, ok bool) {
	if t.project == nil {
		return "", nil, false
	}
	return t.project.show, t.project.raw, true
}

// KindFile is kind's own file as it was read, kinds/<kind>.toml: shown as a
// person reads it, and its bytes; false for a starter, an [[kind]] block or
// a kind with no file.
func (t *Tree) KindFile(kind string) (show string, raw []byte, ok bool) {
	k := t.kinds[kind]
	if k == nil || k.src == nil {
		return "", nil, false
	}
	return k.src.show, k.src.raw, true
}

// KindFiles are the kinds with a file of their own, each once.
func (t *Tree) KindFiles() []string {
	var out []string
	for name, k := range t.kinds {
		if k.src != nil {
			out = append(out, name)
		}
	}
	return out
}
