package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A dry run of the release changes nothing (B-585): make -n ran a recipe line
// that held $(MAKE), and the release's lines did, so `make -n release` made a
// local tag and then ran GoReleaser. task --dry runs no command, and a
// dynamic variable of the release's (sh:) runs even then, so none may tag,
// build or write. The plant holds the clone's Taskfile as it is, on a clean
// main pushed to an origin of its own. (Ported from tooling/repo, where it
// held the Makefile's release, #3450 B2.) The Taskfile is silent, so the
// run is verbose: it prints what it would run, which shows the dry run reached it.
//
// What it costs when this fails: a person or a test asks what a release would
// do and gets a tag on main and a build in dist/.
func TestADryRunOfTheReleaseTagsAndBuildsNothing(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{files: map[string]string{
		"CHANGELOG.md":              "# Changelog\n\n## v9.9.9 (1 November 2026)\n\nWords.\n",
		".changes/unreleased/.keep": "",
	}})
	commitAll(t, p.dir, "the plant")
	identify(t, p.dir)
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare")
	gitIn(t, p.dir, "remote", "add", "origin", origin)
	gitIn(t, p.dir, "push", "-q", "origin", "main")
	gitIn(t, p.dir, "fetch", "-q", "origin")
	// skein proven, which the release asks, leaves a mark instead of answering
	mark := filepath.Join(t.TempDir(), "ran")
	skein := program(t, t.TempDir(), "skein", "#!/bin/sh\necho \"skein $*\" >> "+mark+"\nexit 1\n")
	proofOut := filepath.Join(t.TempDir(), "proof")
	out, _ := p.run(t, pushEnv(skein), "release", "VERSION=v9.9.9", "PROOF_OUT="+proofOut, "--dry", "--verbose")
	if !strings.Contains(out, `git tag -a "$v"`) {
		t.Errorf("task --dry --verbose release did not print the release's commands:\n%s", out)
	}
	if ran := textOf(t, mark); ran != "" {
		t.Errorf("task --dry release ran %q:\n%s", strings.TrimSpace(ran), out)
	}
	if tags := gitIn(t, p.dir, "tag", "--list"); tags != "" {
		t.Errorf("task --dry release made tags %q:\n%s", tags, out)
	}
	for _, f := range []string{filepath.Join(p.dir, "dist"), filepath.Join(p.dir, "out"), proofOut} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("task --dry release made %s:\n%s", f, out)
		}
	}
	if s := gitIn(t, p.dir, "status", "--porcelain"); s != "" {
		t.Errorf("task --dry release changed the tree:\n%s\n%s", s, out)
	}
}
