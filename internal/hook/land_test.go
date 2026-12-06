package hook

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
)

// landFixture is the building phase (it lets every push reach any repo), a
// gate that requires a verdict when strict, main as the default branch, and a
// branch whose tip tree t3 has no verdict, whose parent t2 has one and whose
// grandparent t1 has a skipped one.
func landFixture(t *testing.T, strict bool, runs map[string]string) *fixture {
	t.Helper()
	x := newFixture(t, "builder-2", "building")
	load := x.d.Load
	x.d.Load = func(p string) (*Project, error) {
		pr, err := load(p)
		if err == nil && strict {
			pr.Tree.Formation.Gate = &formation.Gate{LandRequires: formation.LandVerdict}
		}
		return pr, err
	}
	x.d.Runs = func(*formation.Formation, formation.Runs) (runlog.Source, error) { return runlog.Fake{Logs: runs}, nil }
	x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	x.d.Recent = func(_ context.Context, _, ref string, _ int) ([]gitread.Commit, error) {
		if ref == "nope" {
			return nil, errors.New("unknown revision")
		}
		return []gitread.Commit{{SHA: "c3c3c3c3c3c3c3", Tree: "3333333333"}, {SHA: "c2c2c2c2c2c2c2", Tree: "2222222222"}, {SHA: "c1c1c1c1c1c1c1", Tree: "1111111"}}, nil
	}
	return x
}

var landRuns = map[string]string{"docs/runs/2026-10-21.md": "- E2E (e2e): proven shop#1 at c2c2c2c — tree 2222222222: make verify 300 s\n" +
	"- E2E (e2e): proven shop#0 at c1c1c1c — tree 1111111: make verify skipped, no browser run\n"}

// A push that lands a tree with no E2E verdict on the default branch
// is held when the roster asks for one, naming the nearest commit that has
// one, and only recorded when it does not. A skipped verdict is none. A push
// of a verdicted tree, or to another branch, is left alone.
//
// What it costs when this fails: a gate lands a summary commit past the sha it
// ran on, and main holds a tree nobody saw.
func TestALandingWithNoVerdictIsHeldWhenTheRosterAsksAndRecordedWhenNot(t *testing.T) {
	strict := landFixture(t, true, landRuns)
	strict.run("PreToolUse", GuardGate, bash("git push origin HEAD:main"))
	r := denied(t, strict)
	for _, want := range []string{"tree 3333333333", "c3c3c3c3c3c3", "no E2E proof", "land that instead", "c2c2c2c2c2c2:main"} {
		if !strings.Contains(r, want) {
			t.Errorf("the deny lacks %q: %s", want, r)
		}
	}
	// The words name the lines skein proven reads, not the old make verify form.
	for _, want := range []string{"no E2E proof of it", "train on=", "proven <ticket> at <sha>", "skein proven reads"} {
		if !strings.Contains(r, want) {
			t.Errorf("the deny does not name the form the gate reads (%q): %s", want, r)
		}
	}
	if strings.Contains(r, "make verify") {
		t.Errorf("the deny still names make verify: %s", r)
	}
	lax := landFixture(t, false, landRuns)
	lax.run("PreToolUse", GuardGate, bash("git push origin main"))
	if denied(t, lax) != "" || len(lax.events) != 1 || !strings.Contains(lax.events[0].Str("reason"), "no E2E proof") || lax.events[0].Str("decision") != "allow" {
		t.Errorf("a landing with no verdict, roster not asking: denied=%q events=%v", denied(t, lax), lax.events)
	}
	other := landFixture(t, true, landRuns)
	if other.run("PreToolUse", GuardGate, bash("git push origin HEAD:feature")); denied(t, other) != "" {
		t.Error("a push to another branch was held")
	}
	// the tree with a verdict lands; so does one only a skipped run named, by no verdict
	cs := landFixture(t, true, landRuns)
	cs.d.Recent = func(context.Context, string, string, int) ([]gitread.Commit, error) {
		return []gitread.Commit{{SHA: "c2c2c2c2c2c2c2", Tree: "2222222222"}}, nil
	}
	if cs.run("PreToolUse", GuardGate, bash("git push origin HEAD:main")); denied(t, cs) != "" {
		t.Error("a tree with a verdict was held")
	}
	skipped := landFixture(t, true, landRuns)
	skipped.d.Recent = func(context.Context, string, string, int) ([]gitread.Commit, error) {
		return []gitread.Commit{{SHA: "c1c1c1c1c1c1c1", Tree: "1111111"}}, nil
	}
	if skipped.run("PreToolUse", GuardGate, bash("git push origin HEAD:main")); !strings.Contains(denied(t, skipped), "No earlier commit") {
		t.Errorf("a verdict that skipped a tier counted: %q", denied(t, skipped))
	}
}

// The gate on holds what it cannot read, and says so; the gate off records it.
func TestALandingTheGateCannotReadIsHeldWhenTheRosterAsks(t *testing.T) {
	for _, c := range []struct{ cmd, why string }{
		{"git push --all origin", "does not read"},
		{"git push origin nope:main", "unknown revision"},
	} {
		x := landFixture(t, true, landRuns)
		if x.run("PreToolUse", GuardGate, bash(c.cmd)); !strings.Contains(denied(t, x), c.why) {
			t.Errorf("%s: %q", c.cmd, denied(t, x))
		}
		y := landFixture(t, false, landRuns)
		if y.run("PreToolUse", GuardGate, bash(c.cmd)); denied(t, y) != "" {
			t.Errorf("%s: held with the roster not asking", c.cmd)
		}
	}
	x := landFixture(t, true, landRuns)
	x.d.Runs = func(*formation.Formation, formation.Runs) (runlog.Source, error) {
		return nil, errors.New("git fetch failed")
	}
	if x.run("PreToolUse", GuardGate, bash("git push origin HEAD:main")); !strings.Contains(denied(t, x), "run logs could not be read") {
		t.Errorf("unread run logs let a landing through: %q", denied(t, x))
	}
}

// A push carrying only the gate's allow_paths lands under land_requires =
// "verdict" with no verdict; one that mixes in code, or whose paths cannot
// be read, is held. Run-log NOW lines and verdicts are such pushes.
func TestADocsOnlyLandingNeedsNoVerdict(t *testing.T) {
	for _, c := range []struct {
		name  string
		paths []string
		err   error
		want  string
	}{
		{"docs only", []string{"docs/runs/2026-11-04.md"}, nil, ""},
		{"docs and code", []string{"docs/runs/2026-11-04.md", "main.go"}, nil, "no E2E proof"},
		{"paths unread", nil, errors.New("git diff failed"), "could not read what this push carries"},
	} {
		x := landFixture(t, true, landRuns)
		x.d.Changed = func(context.Context, string, string) ([]string, error) { return c.paths, c.err }
		x.run("PreToolUse", GuardGate, bash("git push origin HEAD:main"))
		got := denied(t, x)
		if (c.want == "" && got != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The paths a push carries are read for that push, from the default branch to
// that push's source, not from the checked-out branch's upstream.
// gitread.Changed does the read against real git in its own
// tests; here each push to the default branch asks for its own Src, a docs
// push and a code push in one command are judged apart, and the code one is
// held.
//
// What it costs when this fails: code reaches the default branch with no
// verdict under land_requires = "verdict", the one thing the rule is for.
func TestADocsOnlyLandingIsJudgedOnWhatEachPushLands(t *testing.T) {
	carries := map[string][]string{"docs-only": {"docs/y.md"}, "skein/agent": {"docs/note.md", "main.go"}}
	for _, c := range []struct {
		name, cmd, want string
		asked           []string
	}{
		{"a code branch named", "git push origin skein/agent:main", "no E2E proof", []string{"skein/agent"}},
		{"a docs-only branch", "git push origin docs-only:main", "", []string{"docs-only"}},
		{"a docs push and a code push", "git push origin docs-only:main skein/agent:main", "no E2E proof", []string{"docs-only", "skein/agent"}},
	} {
		x := landFixture(t, true, landRuns)
		var asked []string
		x.d.Changed = func(_ context.Context, _, src string) ([]string, error) {
			asked = append(asked, src)
			return carries[src], nil
		}
		x.run("PreToolUse", GuardGate, bash(c.cmd))
		got := denied(t, x)
		if (c.want == "" && got != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if !slices.Equal(asked, c.asked) {
			t.Errorf("%s: paths read for %v, want %v", c.name, asked, c.asked)
		}
	}
}
