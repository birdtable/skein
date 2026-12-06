package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Linux tests may be proven on a Linux box instead of run on the Mac (the
// operator's ruling for v0.1.0; #888): SKEIN_GO_PROVEN names the tree HEAD
// holds and the release takes it, running the Mac's part alone; it names
// another tree, an abbreviated one among them, or HEAD's with changes beside
// it, and the release refuses and tags nothing. (Ported from tooling/repo,
// where it held scripts/check-linux's SKEIN_LINUX_PROVEN; that script's Docker
// run went with it, as no tier runs Docker since #3457, and its recipe is task
// proof-go's line, which TestTheGoProofPrintsItsTimedLineOnAGreenCleanTree
// holds. #3450 B2.)
//
// What it costs when this fails: a release is cut on a Linux proof of another
// tree, or of a tree the change beside it never reached.
func TestCheckLinuxTakesAProofOfThisTreeAndNoOther(t *testing.T) {
	t.Parallel()
	entry := "# Changelog\n\n## v9.9.9 (1 November 2026)\n\nWords.\n"
	cases := []struct {
		name   string
		proven func(tree string) string
		dirty  bool
		tagged bool
		says   func(tree string) []string
	}{
		{name: "this tree passes without running the Go tiers",
			proven: func(tr string) string { return tr }, tagged: true,
			says: func(tr string) []string {
				return []string{"proven on Linux at tree " + tr + " (SKEIN_GO_PROVEN)", "release-mac ran GOPROVEN=1"}
			}},
		{name: "another tree refuses, naming both",
			proven: func(string) string { return strings.Repeat("a", 40) },
			says:   func(tr string) []string { return []string{strings.Repeat("a", 40), tr, "nothing is tagged"} }},
		{name: "an abbreviated tree is another tree",
			proven: func(tr string) string { return tr[:12] },
			says:   func(string) []string { return []string{"that proof is for another tree"} }},
		{name: "this tree with changes beside it refuses",
			proven: func(tr string) string { return tr }, dirty: true,
			says: func(string) []string { return []string{"the tree is not clean"} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := releasePlant(t, entry)
			tree := strings.TrimSpace(gitIn(t, p.dir, "rev-parse", "HEAD^{tree}"))
			if c.dirty {
				f := filepath.Join(p.dir, "CHANGELOG.md")
				if err := os.WriteFile(f, []byte(entry+"More words.\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, code := p.run(t, pushEnv(skeinSays(t, false), "SKEIN_GO_PROVEN="+c.proven(tree)), "release", "VERSION=v9.9.9")
			tags := strings.TrimSpace(gitIn(t, p.dir, "tag", "--list"))
			if (code == 0) != c.tagged || (tags == "v9.9.9") != c.tagged {
				t.Errorf("exit %d, tags %q, want tagged %v\n%s", code, tags, c.tagged, out)
			}
			if !c.tagged && strings.Contains(out, "release-mac ran") {
				t.Errorf("a refused proof still ran release-mac\n%s", out)
			}
			for _, w := range c.says(tree) {
				if !strings.Contains(out, w) {
					t.Errorf("the release does not say %q\n%s", w, out)
				}
			}
		})
	}
}
