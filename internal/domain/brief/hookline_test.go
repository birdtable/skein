package brief

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A hook that cannot run on the agent's PATH is in its brief, in the
// caller's words, with the one thing not to do about it and whom to tell;
// a brief with no finding names no hooks line. The line sits among the
// fixed lines, after the clones that cannot fetch and before the pickup, so
// the cap cuts it as it cuts them (D25, #1796).
//
// What it costs when this fails: an agent whose hook fails for want of a
// program commits with --no-verify, and nobody was told why.
func TestTheBriefSaysAHookCannotRunAndWhoToTell(t *testing.T) {
	t.Parallel()
	finding := "this repo's pre-commit hook needs lefthook, which is not on your PATH"
	in := Input{Agent: "a", Kind: "k", Lead: "hub", Sync: []string{"/x/acme has not fetched"}, Hooks: []string{finding}}
	got := Render(in)
	want := "hooks            " + finding + ". Do not add --no-verify over it: tell hub.\n"
	if !strings.Contains(got, want) {
		t.Errorf("lacks %q:\n%s", want, got)
	}
	if s, h, p := strings.Index(got, "\nnot synced "), strings.Index(got, "\nhooks "), strings.Index(got, "\npickup "); s >= h || h >= p {
		t.Errorf("the hooks line is not between not synced and pickup:\n%s", got)
	}
	if got := Render(Input{Agent: "a", Kind: "k", Hooks: []string{finding + "."}}); !strings.Contains(got, "PATH. Do not add --no-verify over it: tell your lead.\n") {
		t.Errorf("with no lead named, or a finding ending in a stop:\n%s", got)
	}
	if got := Render(Input{Agent: "a", Kind: "k", Lead: "hub"}); strings.Contains(got, "\nhooks ") || strings.Contains(got, "--no-verify") {
		t.Errorf("a brief with no finding names hooks:\n%s", got)
	}
	// a line past the cap is cut with the fixed lines, never carried past it
	in.Hooks = []string{strings.Repeat("x", Max)}
	c := Capped(in, Max)
	if n := utf8.RuneCountInString(c.Text); n > Max || len(c.Dropped) == 0 || c.Dropped[0].Part != PartFixed {
		t.Errorf("a hooks line past the cap: %d characters, dropped %+v", n, c.Dropped)
	}
}
