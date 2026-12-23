package jobs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// The 26 Oct incident: Bash(npm run gates*) on heavy-test also caught
// gates:docs, gates:fast and gates:grep, so light runs held the heavy
// slot. Check lists what each job catches among the jobs' examples, warns
// of the wide rule, of an example two jobs catch and of a gate no job
// catches, and an except takes an example out of its job (G-537).
//
// What it costs when this fails: a glob that catches more than its author
// meant goes unseen until a light run waits behind a heavy one.
func TestCatchesListsEachJobsScriptsAndWarns(t *testing.T) {
	t.Parallel()
	jobs := map[string]roster.Job{
		"heavy-test": {Slots: 1, Commands: []string{"Bash(npm run gates*)", "Bash(make race*)"},
			Examples: []string{"npm run build", "npm run gates", "npm run gates:docs", "npm run gates:fast", "npm run test:e2e"}},
		"check": {Slots: 2, Commands: []string{"Bash(npm run gates:fast*)", "Bash(make check*)"},
			Examples: []string{"make check", "make race", "npm run gates:fast"}},
		"idle": {Slots: 1},
	}
	said, warn := Catching(jobs)
	wantSaid := []string{
		"check catches make check, npm run gates:fast",
		"heavy-test catches make race, npm run gates:fast, npm run gates, npm run gates:docs",
	}
	if !slices.Equal(said, wantSaid) {
		t.Errorf("said:\n%s\nwant:\n%s", strings.Join(said, "\n"), strings.Join(wantSaid, "\n"))
	}
	wantWarn := []string{
		"jobs.heavy-test: Bash(npm run gates*) catches 3 examples: npm run gates:fast, npm run gates, npm run gates:docs; an except leaves out one it should not hold",
		"npm run gates:fast is caught by jobs check and heavy-test; a run of it waits for heavy-test",
		"npm run test:e2e looks like a gate, and no job catches it",
	}
	if !slices.Equal(warn, wantWarn) {
		t.Errorf("warn:\n%s\nwant:\n%s", strings.Join(warn, "\n"), strings.Join(wantWarn, "\n"))
	}

	// The fix the ticket asks for: an except leaves gates:fast and
	// gates:docs to the light job, and the warnings go.
	heavy := jobs["heavy-test"]
	heavy.Except = []string{"Bash(npm run gates:fast*)", "Bash(npm run gates:docs*)"}
	jobs["heavy-test"] = heavy
	said, warn = Catching(jobs)
	if want := "heavy-test catches make race, npm run gates"; said[1] != want {
		t.Errorf("with except: %q, want %q", said[1], want)
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "test:e2e") {
		t.Errorf("with except, only the loose gate is left: %q", warn)
	}
}

// Two jobs of one pool wait in one queue, so an example both catch takes
// the same slots whichever it matches: no overlap is said. A job that
// catches nothing says so.
func TestAPooledOverlapIsNoWarning(t *testing.T) {
	t.Parallel()
	jobs := map[string]roster.Job{
		"a":    {Slots: 2, Pool: "heavy", Commands: []string{"Bash(make race*)"}, Examples: []string{"make race"}},
		"b":    {Slots: 2, Pool: "heavy", Commands: []string{"Bash(make race)"}},
		"none": {Slots: 1, Commands: []string{"Bash(npm run nope*)"}},
	}
	said, warn := Catching(jobs)
	if len(warn) != 0 {
		t.Errorf("pooled overlap warned: %q", warn)
	}
	if !slices.Contains(said, "none catches none of the examples") {
		t.Errorf("said: %q", said)
	}
}

// Nothing is listed where no job has commands or no job names an example,
// and each example is tried once, whichever jobs name it.
//
// What it costs when this fails: check prints a listing of nothing, or the
// same line twice.
func TestCatchingListsOnlyConfiguredExamples(t *testing.T) {
	t.Parallel()
	if said, warn := Catching(map[string]roster.Job{"check": {Slots: 1, Examples: []string{"make check"}}}); said != nil || warn != nil {
		t.Errorf("no job with commands: %q %q", said, warn)
	}
	if said, warn := Catching(map[string]roster.Job{"check": {Slots: 1, Commands: []string{"Bash(make check)"}}}); said != nil || warn != nil {
		t.Errorf("no examples: %q %q", said, warn)
	}
	got := Examples(map[string]roster.Job{
		"b": {Examples: []string{"make check", " ", "make race"}},
		"a": {Examples: []string{"make race"}},
	})
	if want := []Script{{"a", "make race"}, {"b", "make check"}}; !slices.Equal(got, want) {
		t.Errorf("examples: %v, want %v", got, want)
	}
}

// The package reads no tool's own file: what a job's rules are tried
// against is configuration, never a package.json or a Makefile of a repo
// (skein is agnostic to the tools agents use).
//
// What it costs when this fails: skein reads, and comes to depend on, the
// files of the tools its agents happen to use.
func TestTheJobsReadNoToolsFile(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{`"package.json"`, `"Makefile"`} {
			if strings.Contains(string(b), name) {
				t.Errorf("%s names %s: a job's rules are tried on its configured examples", f, name)
			}
		}
	}
}
