package roster_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

// A roster that keeps run logs, or holds a landing for a verdict, and names no
// tiers is told that no train line proves a tree, and the lines to add; one
// that names them, or does neither, is told nothing.
//
// What it costs when this fails: a project that updates skein has every
// landing refused, and learns why only from the refusal.
func TestARosterWithNoTiersIsToldTheLineToAdd(t *testing.T) {
	t.Parallel()
	const base = "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n"
	const agent = "[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"
	for name, c := range map[string]struct {
		toml string
		want []string
	}{
		"run logs, no tiers":         {"[runs]\nrepo = \"acme/hq\"\n", []string{"[runs] names no tiers", "no train line proves a tree", "add tiers = [", "under [runs]"}},
		"a held landing, no runs":    {"[gate]\nland_requires = \"verdict\"\n", []string{"land_requires", "no [runs]", "no run proves a tree", "add [runs] with repo", "tiers = ["}},
		"a held landing and no tier": {"[gate]\nland_requires = \"verdict\"\n[runs]\nrepo = \"acme/hq\"\n", []string{"no train line proves a tree", "refused", "add tiers = ["}},
		"tiers":                      {"[gate]\nland_requires = \"verdict\"\n[runs]\nrepo = \"acme/hq\"\ntiers = [\"race\"]\n", nil},
		"neither":                    {"", nil},
	} {
		f, err := rostertree.ParseRoster("skein.toml", []byte(base+c.toml+agent))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := f.NoTiers()
		if len(c.want) == 0 && got != "" {
			t.Errorf("%s: told %q", name, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: told %q, which lacks %q", name, got, w)
			}
		}
	}
}
