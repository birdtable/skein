package cmd

// The build's name: the release git describe found, and the commit beside it.

import (
	"encoding/json"
	"strings"
	"testing"
)

// A release names its commit beside it, the line skein version and every
// other command open on, and a version that already names its commit, past a
// tag or with none, says it once. A build the Makefile did not stamp is v0.0.0
// and what Go recorded, never a bare "dev" that cannot be checked against
// anything.
//
// What it costs when this fails: skein version names a commit twice or not at all, or an unstamped build reads as a release.
func TestTheStampNamesTheReleaseAndItsCommitOnce(t *testing.T) {
	t.Parallel()
	cases := []struct{ version, commit, want string }{
		{"v0.1.0", "6b0dd94", "v0.1.0 (6b0dd94)"},
		{"v0.1.0-3-gabc1234", "abc1234", "v0.1.0-3-gabc1234"},
		{"v0.0.0-6b0dd94", "6b0dd94", "v0.0.0-6b0dd94"},
		{"v0.0.0-6b0dd94-dirty", "6b0dd94", "v0.0.0-6b0dd94-dirty"},
		{"v0.0.0-6b0dd94", "", "v0.0.0-6b0dd94"},
	}
	for _, c := range cases {
		if got := Build(c.version, c.commit).String(); got != c.want {
			t.Errorf("Build(%q, %q) = %q, want %q", c.version, c.commit, got, c.want)
		}
	}
	if got := Build("", "").Version; !strings.HasPrefix(got, "v0.0.0-") || got == "v0.0.0-" {
		t.Errorf("an unstamped build calls itself %q", got)
	}
}

// --json keeps the two apart, for a program that records what it ran.
//
// What it costs when this fails: a program reading version --json gets the release and commit as one string.
func TestVersionJSONKeepsTheReleaseAndTheCommitApart(t *testing.T) {
	out, code := capture(t, func() int { return Version("v0.1.0", "6b0dd94", true) })
	var r Report
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 0 {
		t.Fatalf("exit %d, %v:\n%s", code, err, out)
	}
	if r != (Report{Schema: 1, Version: "v0.1.0", Commit: "6b0dd94"}) {
		t.Errorf("%+v", r)
	}
}
