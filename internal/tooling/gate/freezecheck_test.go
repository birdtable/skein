package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A commit for each planted head, and main's and a tree.
const (
	shaGreen = "1111111111111111111111111111111111111111"
	shaRed   = "2222222222222222222222222222222222222222"
	shaOld   = "3333333333333333333333333333333333333333"
	shaNew   = "4444444444444444444444444444444444444444"
	shaMain  = "9999999999999999999999999999999999999999"
	shaTree  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// greenLine and redLine are the head check's lines, as headCheck writes them.
func greenLine(pr, sha string) string {
	return "HEAD-CHECK (seat): " + pr + " at " + sha + " on main " + shaMain + " — tree " + shaTree + ": lint=40 repo=30 go=20 race=50 load=3.1"
}

func redLine(pr, sha, reds string) string {
	return "HEAD-CHECK (seat): " + pr + " at " + sha + " on main " + shaMain + " — red: " + reds + "; lint=40 repo=30 go=20 race=50 load=3.1"
}

// freezeRun writes each run log under a folder of the test's own and runs
// gate freeze-check on heads over them, oldest (the first name) first.
func freezeRun(t *testing.T, heads string, logs map[string]string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for _, name := range slices.Sorted(maps.Keys(logs)) {
		text := logs[name]
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	var out, errs strings.Builder
	code := run(append([]string{"freeze-check", heads}, paths...), &out, &errs)
	return out.String() + errs.String(), code
}

// Test 13 (#3836, LC-1): before a cut, the freeze check holds each of a
// drain's heads to its head check's line at its exact commit, the newest
// one in the run logs. Each case plants one head that has a fault beside
// one that is green, and the green one alone passes: a head with no line,
// with lines only for another commit (the head moved after its check), and
// with a red tier, named; a head whose red line was checked green again at
// the same commit passes, and one whose green line went red does not.
//
// What it costs when this fails: a head whose own tiers were never run, or
// ran red, or ran on a commit before its last push, is frozen into a drain
// whose proof then fails on it alone (10 of 12 failed drain proofs on 3 Dec).
func TestTheFreezeCheckNamesEachHeadWithoutAGreenLineAtItsCommit(t *testing.T) {
	t.Parallel()
	day1, day2 := "2026-12-03.md", "2026-12-04.md"
	cases := []struct {
		name, heads string
		logs        map[string]string
		code        int
		want        []string
	}{
		{"all green", "#1=" + shaGreen[:8] + " #2 at " + shaRed,
			map[string]string{day1: "- " + greenLine("#1", shaGreen) + "\n", day2: "NOW (seat): x\n" + greenLine("#2", shaRed) + "\n"},
			0, []string{"#1 at 11111111: green", "#2 at " + shaRed + ": green", "every one of 2 heads"}},
		{"no line", "#1=" + shaGreen + "\n#2=" + shaRed,
			map[string]string{day2: greenLine("#1", shaGreen) + "\n"},
			1, []string{"#1 at " + shaGreen + ": green", "#2 at " + shaRed + ": no head check line in the run logs", "1 of 2 heads"}},
		{"another commit", "#1=" + shaGreen + ",#2=" + shaNew,
			map[string]string{day1: greenLine("#2", shaOld) + "\n", day2: greenLine("#1", shaGreen) + "\n"},
			1, []string{"#1 at " + shaGreen + ": green", "#2 at " + shaNew + ": no head check at this commit; the run logs hold one only for 33333333", "1 of 2 heads"}},
		{"red tier", "#1=" + shaGreen + ",#2=" + shaRed,
			map[string]string{day2: greenLine("#1", shaGreen) + "\n" + redLine("#2", shaRed, "repo (exit 1), race (exit 1)") + "\n"},
			1, []string{"#1 at " + shaGreen + ": green", "#2 at " + shaRed + ": red: repo (exit 1), race (exit 1)", "1 of 2 heads"}},
		{"newest line wins", "#1=" + shaGreen + ",#2=" + shaRed,
			map[string]string{
				day1: redLine("#1", shaGreen, "go (exit 1)") + "\n" + greenLine("#2", shaRed) + "\n",
				day2: greenLine("#1", shaGreen) + "\n" + redLine("#2", shaRed, "lint (exit 1)") + "\n"},
			1, []string{"#1 at " + shaGreen + ": green", "#2 at " + shaRed + ": red: lint (exit 1)", "1 of 2 heads"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out, code := freezeRun(t, c.heads, c.logs)
			if code != c.code {
				t.Errorf("exit %d, want %d\n%s", code, c.code, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("no %q in:\n%s", w, out)
				}
			}
		})
	}
	t.Run("a file of heads", func(t *testing.T) {
		t.Parallel()
		list := filepath.Join(t.TempDir(), "heads")
		if err := os.WriteFile(list, []byte("#1 "+shaGreen+"\n\n#2="+shaRed+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, code := freezeRun(t, list, map[string]string{day2: greenLine("#1", shaGreen) + "\n"})
		if code != 1 || !strings.Contains(out, "#2 at "+shaRed+": no head check line") {
			t.Errorf("a file naming two heads, one with no line: exit %d\n%s", code, out)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		t.Parallel()
		if out, code := freezeRun(t, "#1=main", nil); code != 2 || !strings.Contains(out, `"#1=main" is not a head`) {
			t.Errorf("a head without its commit: exit %d\n%s", code, out)
		}
		var o, e strings.Builder
		if code := run([]string{"freeze-check", "#1=" + shaGreen, filepath.Join(t.TempDir(), "gone.md")}, &o, &e); code != 1 || !strings.Contains(e.String(), "is unread") {
			t.Errorf("an unread run log: exit %d\n%s%s", code, o.String(), e.String())
		}
	})
}

// The freeze check's task reads the run logs as skein proven does: the
// default branch of the clone's origin, fetched, over the last three UTC
// days. The plant's runs repo holds, at the clone, a green line for #1 in a
// log four days old, out of the window; the clone then commits a green line
// for #2 that it never pushes, and origin a green line for #3 after the
// clone was made, a day after #3's red one. Only #3 is green, its newest
// line read last, so the check names #1 and #2.
//
// What it costs when this fails: the check reads a line no one pushed, an
// old one, or a stale checkout, and a head goes into the freeze on it.
func TestTheFreezeCheckTaskReadsTheFetchedDefaultBranch(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{})
	day := func(back int) string {
		return "docs/runs/" + time.Now().UTC().AddDate(0, 0, -back).Format("2006-01-02") + ".md"
	}
	origin, clone := filepath.Join(p.dir, "origin"), filepath.Join(p.dir, "clone")
	write := func(repo, path, text string) {
		t.Helper()
		f := filepath.Join(repo, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		p.git(t, "-C", repo, "add", "-A")
		p.git(t, "-C", repo, "commit", "-q", "-m", path)
	}
	p.git(t, "init", "-q", "-b", "main", origin)
	write(origin, day(4), greenLine("#1", shaGreen)+"\n")
	write(origin, day(2), redLine("#3", shaNew, "race (exit 1)")+"\n")
	p.git(t, "clone", "-q", origin, clone)
	write(clone, day(0), greenLine("#2", shaRed)+"\n")
	write(origin, day(1), greenLine("#3", shaNew)+"\n")

	out, code := p.run(t, nil, "freeze-check", "HEADS=#1="+shaGreen+" #2="+shaRed+" #3="+shaNew, "RUNS="+clone)
	for _, w := range []string{
		"#1 at " + shaGreen + ": no head check line",
		"#2 at " + shaRed + ": no head check line",
		"#3 at " + shaNew + ": green",
		"2 of 3 heads",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in:\n%s", w, out)
		}
	}
	if code == 0 {
		t.Errorf("two heads with no line read: exit 0\n%s", out)
	}
	if out, code := p.run(t, nil, "freeze-check", "HEADS=#3="+shaNew, "RUNS="+filepath.Join(p.dir, "none")); code == 0 {
		t.Errorf("a clone that cannot be fetched: exit 0\n%s", out)
	}
}
