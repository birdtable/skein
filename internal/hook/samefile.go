package hook

import (
	"os"
	"path/filepath"
)

// sameFile is whether a and b name one file: one path once each is cleaned
// with the system's separator, or, where the spellings still differ, two
// names the file system itself says are one file (os.SameFile). The runtime
// reports a watched file as it spells it, with / for the separator, a drive
// letter in another case or a link followed, and only the file system knows
// whether a name's case matters. A name that is not there is no file, so it
// is the same as none.
func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = filepath.Clean(filepath.FromSlash(a)), filepath.Clean(filepath.FromSlash(b))
	if a == b {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}
