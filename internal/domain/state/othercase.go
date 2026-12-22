package state

import "strings"

// OtherCase is whether path is dir but for letter case, each in the form a
// record is matched by. Match takes such a folder for no agent's, by its text
// alone, though it is the same folder where the file system ignores case. What
// deletes or archives asks this too, and keeps what it would have taken.
func OtherCase(path, dir string) bool {
	p, perr := resolved(path)
	d, derr := resolved(dir)
	return perr == nil && derr == nil && p != d && strings.EqualFold(p, d)
}
