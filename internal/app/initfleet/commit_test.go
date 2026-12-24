package initfleet

import (
	"testing"
)

// The last step's row says what a commit takes, and the lines to type name each
// file by its own path and never a folder.
//
// What it costs when this fails: a person commits, by skein's own lines, a file
// of theirs that was in kinds/ already.
func TestWhatANewFleetsCommitTakes(t *testing.T) {
	t.Parallel()
	of := func(paths ...string) (d Made) {
		for _, p := range paths {
			d.files = append(d.files, wrote{path: p})
		}
		return d
	}
	for _, c := range []struct {
		d         Made
		what, add string
	}{
		{Made{}, "skein.toml", "git add skein.toml"},
		{of("skein.toml", "docs/runs/a.md"), "skein.toml and docs/runs/", "git add skein.toml docs/runs/a.md"},
		{of("skein.toml", "kinds/a.md"), "skein.toml and 1 file in kinds/", "git add skein.toml kinds/a.md"},
		{of("skein.toml", "kinds/a.md", "kinds/b.toml"), "skein.toml and 2 files in kinds/", "git add skein.toml kinds/a.md kinds/b.toml"},
		{of("skein.toml", "kinds/a.md", "docs/runs/a.md"), "skein.toml, 1 file in kinds/ and docs/runs/", "git add skein.toml kinds/a.md docs/runs/a.md"},
	} {
		if c.d.What() != c.what || c.d.Typed()[0] != c.add {
			t.Errorf("it takes %q by %q, not %q by %q", c.d.What(), c.d.Typed()[0], c.what, c.add)
		}
	}
}
