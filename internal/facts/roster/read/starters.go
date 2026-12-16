package read

// The starter kinds: builder, e2e, lead and reviewer, each a few lines,
// carried in the binary (kernel/starter holds the embed) so a small project
// needs no kinds/ folder. Config gets their bytes through spec.ConfigFiles
// and puts them in its tree below any kinds/<kind>.toml: a file of the same
// name replaces a starter whole; this reads them as a kind's Doc.

import (
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/starter"
)

// starterLevel is the config level a starter is read at: a kind's.
const starterLevel = "kind"

// Starters are the starter kinds' names, in order.
func Starters() []string { return starter.Names() }

// Starter is the starter kind's file, as kinds/<kind>.toml would hold it,
// and false when name is not one.
func Starter(name string) ([]byte, bool) { return starter.File(name) }

// StarterShow is how a starter is named where a file's path would be: it is
// in no file.
func StarterShow(name string) string { return "skein's starter " + name }

// StarterDoc is the starter kind's file read as a kind's Doc, its Path the
// name StarterShow gives it, and false when name is not one.
func StarterDoc(name string) (spec.Doc, bool, error) {
	b, ok := Starter(name)
	if !ok {
		return spec.Doc{}, false, nil
	}
	d, err := Parse(StarterShow(name), starterLevel, b)
	return d, true, err
}
