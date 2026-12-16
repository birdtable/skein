// Package starter carries the starter kinds, builder, e2e, lead and
// reviewer, each a few lines, in the binary so a small project needs no
// kinds/ folder. It is a leaf, so the machine file's adapter, which fills
// spec.ConfigFiles, can hand them over without importing the roster's
// reader, which reads them as a Doc. The embed is temporary: the built-in
// default becomes the solo roster only.
package starter

import (
	"embed"
	"slices"
)

//go:embed starters/*.toml
var fs embed.FS

// Names are the starter kinds' names, in order.
func Names() []string { return []string{"builder", "e2e", "lead", "reviewer"} }

// File is the starter kind's file, as kinds/<kind>.toml would hold it, and
// false when name is not one.
func File(name string) ([]byte, bool) {
	if !slices.Contains(Names(), name) {
		return nil, false
	}
	b, err := fs.ReadFile("starters/" + name + ".toml")
	return b, err == nil
}

// Kinds is the starters as a spec.StarterKinds.
type Kinds struct{}

// Starters is Names.
func (Kinds) Starters() []string { return Names() }

// Starter is File.
func (Kinds) Starter(name string) ([]byte, bool) { return File(name) }
