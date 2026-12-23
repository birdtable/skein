package rostertree

// The starter kinds, built into the binary by facts/roster/read and handed
// over as bytes through spec.ConfigFiles: rostertree puts each in the tree as
// the built-in kind layer. A kinds/<kind>.toml of the same name replaces a
// starter whole; a kinds/<kind>.md beside one adds its card.

import "github.com/birdtable/skein/internal/kernel/spec"

// Starter is the starter kind's file, as kinds/<kind>.toml would hold it,
// and false when name is not one or no config files' reader is wired.
func Starter(name string) ([]byte, bool) {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil, false
	}
	return files.Starter(name)
}

// starterShow is how config show names a starter: it is in no file.
func starterShow(name string) string { return "skein's starter " + name }
