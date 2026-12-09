package read

// The starter kinds: builder, e2e, lead and reviewer, each a few lines,
// carried in the binary so a small project needs no kinds/ folder. Their
// bytes are handed to the caller, which puts them in its tree below any
// kinds/<kind>.toml: a file of the same name replaces a starter whole.

import (
	"embed"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

//go:embed starters/*.toml
var starterFS embed.FS

// starterLevel is the config level a starter is read at: a kind's.
const starterLevel = "kind"

// Starters are the starter kinds' names, in order.
func Starters() []string { return []string{"builder", "e2e", "lead", "reviewer"} }

// Starter is the starter kind's file, as kinds/<kind>.toml would hold it,
// and false when name is not one.
func Starter(name string) ([]byte, bool) {
	if !slices.Contains(Starters(), name) {
		return nil, false
	}
	b, err := starterFS.ReadFile("starters/" + name + ".toml")
	return b, err == nil
}

// StarterKinds is the starters as a spec.StarterKinds, which the binaries
// hand the config files' reader.
type StarterKinds struct{}

// Starters is Starters.
func (StarterKinds) Starters() []string { return Starters() }

// Starter is Starter.
func (StarterKinds) Starter(name string) ([]byte, bool) { return Starter(name) }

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
