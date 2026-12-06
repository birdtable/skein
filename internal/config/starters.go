package config

// The starter kinds: builder, e2e, lead and reviewer, each a few lines,
// shipped in the binary so a small project needs no kinds/ folder. A
// kinds/<kind>.toml of the same name replaces a starter whole; a
// kinds/<kind>.md beside one adds its card.

import (
	"embed"
	"fmt"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/formation"
)

//go:embed starters/*.toml
var starterFS embed.FS

// Starters are the starter kinds' names.
var Starters = []string{"builder", "e2e", "lead", "reviewer"}

// Starter is the starter kind's file, as kinds/<kind>.toml would hold it,
// and false when name is not one.
func Starter(name string) ([]byte, bool) {
	if !slices.Contains(Starters, name) {
		return nil, false
	}
	b, err := starterFS.ReadFile("starters/" + name + ".toml")
	return b, err == nil
}

// starterShow is how config show names a starter: it is in no file.
func starterShow(name string) string { return "skein's starter " + name }

// readStarters puts each starter kind in the tree, below any file.
func (t *Tree) readStarters() []error {
	var errs []error
	for _, name := range Starters {
		b, _ := Starter(name)
		m := map[string]any{}
		if err := toml.Unmarshal(b, &m); err != nil {
			errs = append(errs, fmt.Errorf("the starter kind %s does not read, which is a bug in skein: %w", name, err))
			continue
		}
		s := &source{show: starterShow(name), raw: b, lines: formation.KeyLines(b), level: Kind, name: name}
		l, more := t.settings(m, Kind, s, "", name, blockSkip(m)...)
		errs = append(errs, more...)
		errs = append(errs, t.runtimeBlock(l, m, Kind, s, name)...)
		t.kinds[name] = &kindDef{name: name, layer: l, file: s.show, builtin: true}
	}
	return errs
}

// blankKind is the kinds/<kind>.toml add writes for a kind with no starter:
// every key it may set, commented, so a person fills in only what differs.
func blankKind(name string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# The %s kind: what every %s agent runs with. Uncomment what differs from skein.toml's [defaults].\n", name, name)
	var block strings.Builder
	for _, k := range keys {
		if !slices.Contains(k.levels, Kind) || slices.Equal(k.levels, kOnly) {
			continue
		}
		to := &b
		if isRuntimeKey(k.name) {
			to = &block
		}
		fmt.Fprintf(to, "# %s =\n", k.name)
	}
	fmt.Fprintf(&b, "\n[runtime.%s]\n%s", formation.Runtimes[0], block.String())
	return []byte(b.String())
}

// KindTemplate is the file add writes for a kind the tree does not declare
// in a file: the starter's, or a blank one.
func KindTemplate(name string) []byte {
	if b, ok := Starter(name); ok {
		return b
	}
	return blankKind(name)
}
