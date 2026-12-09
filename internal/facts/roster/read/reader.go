package read

// Reader is the starters and the key-line reader as a spec.RosterText,
// which the binaries hand the config files' reader: the config tree is
// below this layer and takes them through it.
type Reader struct{}

// Starters is Starters.
func (Reader) Starters() []string { return Starters() }

// Starter is Starter.
func (Reader) Starter(name string) ([]byte, bool) { return Starter(name) }

// KeyLines is KeyLines.
func (Reader) KeyLines(src []byte) map[string]int { return KeyLines(src) }

// TableLines is TableLines.
func (Reader) TableLines(src []byte) map[string]int { return TableLines(src) }
