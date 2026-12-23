package runlog

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
)

const trainTree = "c3332603c3332603c3332603c3332603c3332603"

// trainLine is a train line whose note is note after "tree c3332603: train ", for tree c3332603.
func trainLine(fields string) string {
	return "E2E (e2e): proven #69 at a36f13f - tree c3332603: train " + fields
}

const trainFull = "on=linux start=2026-11-01T18:00:00Z end=2026-11-01T18:09:00Z go=41 race=88 accept=70 lint=33 fuzz=20 secrets=4 vuln=reused schema=3 page=60 browser=unreached bin=skein:ab12cd,testsel:ef34"

// owed is a project's [runs] tiers, the ones trainFull holds.
func owed() []string {
	return []string{"go", "race", "accept", "lint", "fuzz", "secrets", "vuln=reused", "schema", "page=unreached", "browser=unreached"}
}

// without is trainFull minus the field k.
func without(k string) string {
	var out []string
	for _, f := range strings.Fields(trainFull) {
		if !strings.HasPrefix(f, k+"=") {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}

// A train line proves its tree when it holds every owed tier as its seconds,
// reused where the line allows it (vuln) and unreached where it allows that (page, browser). A
// tier missing, one that reads "skipped" or any other word, and a word the tier does not allow,
// prove nothing.
//
// What it costs when this fails: a train that skipped its race run is taken for a proof, and the
// tree lands with one tier never run.
func TestATrainLineProvesOnlyWithEveryTier(t *testing.T) {
	prove := func(fields string) bool {
		_, ok := ProvenTree(vsOf(trainLine(fields), "docs/runs/2026-11-01.md"), trainTree, owed())
		return ok
	}
	if !prove(trainFull) {
		t.Fatal("a train line with every tier proves nothing")
	}
	for _, k := range []string{"go", "race", "accept", "lint", "fuzz", "secrets", "vuln", "schema", "page", "browser", "bin", "on", "start", "end"} {
		if prove(without(k)) {
			t.Errorf("the train line without %s proves its tree", k)
		}
	}
	for _, c := range []struct{ field, value string }{
		{"race", "skipped"}, {"go", "unreached"}, {"vuln", "unreached"}, {"page", "reused"}, {"browser", "skipped"},
		{"accept", "-"}, {"lint", ""}, {"fuzz", "1e3"}, {"schema", "12 s"}, {"secrets", "failed"},
	} {
		line := strings.Replace(trainFull, c.field+"="+fieldValue(c.field), c.field+"="+c.value, 1)
		if prove(line) {
			t.Errorf("%s=%q proves its tree", c.field, c.value)
		}
	}
	for _, ok := range []string{"vuln=3.5", "page=unreached", "browser=71s", "vuln=reused"} {
		k, v, _ := strings.Cut(ok, "=")
		if !prove(strings.Replace(trainFull, k+"="+fieldValue(k), k+"="+v, 1)) {
			t.Errorf("%s proves nothing", ok)
		}
	}
	if prove(trainFull + " race=1") {
		t.Error("a repeated tier proves its tree")
	}
	// the tiers are the project's: one it does not name is not owed, one it names is, and a
	// project that names none has no tree proven by a train line
	for _, c := range []struct {
		name, fields string
		tiers        []string
		want         bool
	}{
		{"a tier the project does not owe", without("race"), []string{"go", "lint"}, true},
		{"a tier of the project's own", trainFull, []string{"go", "smoke"}, false},
		{"a tier of the project's own, run", trainFull + " smoke=9", []string{"go", "smoke"}, true},
		{"no tiers", trainFull, nil, false},
	} {
		if _, ok := ProvenTree(vsOf(trainLine(c.fields), "x"), trainTree, c.tiers); ok != c.want {
			t.Errorf("%s: proven %v, want %v", c.name, ok, c.want)
		}
	}
	// the tree it names is the tree asked for, and a failed line below it revokes it
	if _, ok := ProvenTree(vsOf(trainLine(trainFull), "x"), "d94de7d0d94de7d0d94de7d0d94de7d0d94de7d0", owed()); ok {
		t.Error("a train line proves another tree")
	}
	failed := "E2E (e2e): failed #69 at a36f13f - tree c3332603: race timed out"
	if _, ok := ProvenTree(vsOf(trainLine(trainFull)+"\n"+failed, "x"), trainTree, owed()); ok {
		t.Error("a failed line did not revoke a train line")
	}
}

// fieldValue is the value trainFull gives k.
func fieldValue(k string) string {
	for _, f := range strings.Fields(trainFull) {
		if v, ok := strings.CutPrefix(f, k+"="); ok {
			return v
		}
	}
	return ""
}

// The old forms, "tree <hash>: make verify" and the Linux box's five commands, are read only
// before the first train line in a text; after it they prove nothing, and a train line proves at
// any place. A short train line still ends them.
//
// What it costs when this fails: a pre-train proof pasted below the cutover goes on opening the
// gate, with no tier of the train behind it.
func TestOldProofFormsReadOnlyBeforeTheFirstTrainLine(t *testing.T) {
	verify := "E2E (e2e): proven #1 at a36f13f - tree c3332603: make verify"
	linux := "E2E (e2e): proven #2 at a36f13f - tree c3332603: go, race, accept, lint, fuzz"
	train := trainLine(trainFull)
	short := trainLine(without("race"))
	otherTrain := "E2E (e2e): proven #4 at b47a24b - tree e05f08e1: train " + trainFull
	for _, c := range []struct {
		name  string
		lines []string
		want  bool
	}{
		{"the verify form alone", []string{verify}, true},
		{"the Linux form alone", []string{linux}, true},
		{"the verify form before a train line of another tree", []string{verify, otherTrain}, true},
		{"the Linux form before a train line of another tree", []string{linux, otherTrain}, true},
		{"the verify form after a train line of another tree", []string{otherTrain, verify}, false},
		{"the Linux form after a train line of another tree", []string{otherTrain, linux}, false},
		{"the verify form after a short train line", []string{short, verify}, false},
		{"a train line after the old forms", []string{verify, linux, train}, true},
		{"a train line before the old forms", []string{train, verify}, true},
		{"a short train line alone", []string{short}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, ok := ProvenTree(vsOf(strings.Join(c.lines, "\n"), "docs/runs/2026-11-01.md"), trainTree, owed()); ok != c.want {
				t.Errorf("ProvenTree = %v, want %v", ok, c.want)
			}
		})
	}
	// ProvedHash names the hash a train line proves, as it does for the old forms
	vs := vsOf(train, "x")
	if h := ProvedHash(vs[0], trainTree, owed()); h != "c3332603" {
		t.Errorf("ProvedHash of a train line = %q", h)
	}
}

// An unproven tree says what would prove it: once a run log holds a train line it names the
// train line, as the old "make verify" form no longer proves anything there, and before one it
// still says make verify. With no [runs] tiers it says that no train line proves a tree, and what to list.
//
// What it costs when this fails: a person told "no E2E verdict names it with make verify" runs
// make verify, writes the old line, and finds it refused again; or a project that lists no tiers
// is told its complete train line is not there.
func TestAnUnprovenTreeNamesTheFormThatWouldProveIt(t *testing.T) {
	t.Parallel()
	tiers := "tiers = [\"" + strings.Join(owed(), "\", \"") + "\"]\n"
	other := "E2E (e2e): proven #4 at b47a24b - tree e05f08e1: train " + trainFull
	for _, c := range []struct{ name, tiers, log, want, not string }{
		{"a log with no train line", tiers, "NOW (e2e): idle", "make verify", "train line"},
		{"a log with a train line of another tree", tiers, other, "train line names it", "make verify"},
		{"a train line of this tree and no tiers", "", trainLine(trainFull), "[runs] names no tiers", "make verify"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, err := formation.Parse("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n"+c.tiers+"[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"))
			if err != nil {
				t.Fatal(err)
			}
			open := func(*formation.Formation, formation.Runs) (Source, error) {
				return Fake{Logs: map[string]string{"docs/runs/2026-11-01.md": c.log + "\n"}}, nil
			}
			at := time.Date(2026, 11, 1, 20, 0, 0, 0, time.UTC)
			_, ok, refused, _ := ProofOf(context.Background(), f, trainTree, at.Add(-time.Hour), open, nil)
			if ok || !strings.Contains(refused, c.want) || strings.Contains(refused, c.not) {
				t.Errorf("refused = %v %q, want it to say %q and not %q", ok, refused, c.want, c.not)
			}
		})
	}
}
