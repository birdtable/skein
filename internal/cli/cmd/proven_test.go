package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// provenTrees are the commits the proven tests' verdicts name, each with its tree.
var provenTrees = map[string]string{
	"a36f13f": "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9",
	"1111111": "1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a",
	"2222222": "2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b",
	"b0b0b0b": "ffffffffffffffffffffffffffffffffffffffff",
}

// commitTrees reads a commit's tree from trees, as git would in the clone, and fails as git
// does for a commit the clone does not hold.
func commitTrees(trees map[string]string) func(context.Context, string) (string, error) {
	return func(_ context.Context, sha string) (string, error) {
		if t, ok := trees[sha]; ok {
			return t, nil
		}
		return "", errors.New("unknown revision " + sha)
	}
}

// skein proven takes a verdict's tree only where the line's commit is that tree in the
// clone. A line whose commit's tree is another reports no proof and names the line and both
// hashes; a line that names no commit cannot be checked and proves nothing; a commit the clone
// cannot read is unread, so the hook runs its check (R9).
//
// What it costs when this fails: a mistyped or stale line, its tree copied from another run,
// proves a tree make verify never ran on, and the push to main skips make check.
func TestProvenRefusesALineWhoseCommitIsNotItsTree(t *testing.T) {
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	reportNow = func() time.Time { return time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { reportNow = time.Now })
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	logOf := func(line string) func(*formation.Formation, formation.Runs) (runlog.Source, error) {
		return func(*formation.Formation, formation.Runs) (runlog.Source, error) {
			return runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-23.md": line + "\n"}}, nil
		}
	}
	for _, c := range []struct {
		name, line string
		want       int
		say        []string
	}{
		{"its commit is its tree", "E2E (e2e): proven #217 at a36f13f — tree d94de7d: make verify", ending.Code(ending.Done), []string{"proven by e2e: proven #217 at a36f13f"}},
		{"its commit is another tree", "E2E (e2e): proven #217 at b0b0b0b — tree d94de7d: make verify", ending.Code(ending.Failed),
			[]string{"not proven: docs/runs/2026-10-23.md:1 names commit b0b0b0b, whose tree is ffffffffffffffffffffffffffffffffffffffff, not tree d94de7d"}},
		{"it names no commit", "E2E (e2e): proven #217 — tree d94de7d: make verify", ending.Code(ending.Failed), []string{"not proven: docs/runs/2026-10-23.md:1 names no commit"}},
		{"its commit is not in the clone", "E2E (e2e): proven #217 at c0c0c0c — tree d94de7d: make verify", ending.Code(ending.Failed),
			[]string{"not shown proven: docs/runs/2026-10-23.md:1: commit c0c0c0c: unknown revision c0c0c0c unread"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, code := capture(t, func() int { return proven(f, tree, logOf(c.line), commitTrees(provenTrees)) })
			if code != c.want {
				t.Errorf("exit %d, want %d: %s", code, c.want, out)
			}
			for _, s := range c.say {
				if !strings.Contains(out, s) {
					t.Errorf("%q does not say %q", out, s)
				}
			}
		})
	}
}
