package jobs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/machine"
)

// A Makefile's targets are the words before a rule's colon, and nothing a
// recipe, an assignment, a define block, a pattern or a special target
// holds (G-537).
//
// What it costs when this fails: check lists a variable or a recipe line as
// a script, and warns of a glob that catches it.
func TestMakeTargetsAreTheRulesAPersonRuns(t *testing.T) {
	t.Parallel()
	mk := strings.Join([]string{
		"# a comment: with a colon",
		".PHONY: race check",
		"GO := go",
		"LDFLAGS ::= -s",
		"X = a:b",
		"export Y := 1",
		"race check: build",
		"\tgo test -race ./... # recipe: colon",
		"check-fast:: ; @true",
		"%.o: %.c",
		"$(BIN): x",
		"bin/skein: main.go",
		"define HELP",
		"usage: make",
		"endef",
		"FILES = a \\",
		"  b:c",
		"e2e : ; true",
		"lint: GOFLAGS=-mod=mod",
		"",
	}, "\r\n")
	got := MakeTargets([]byte(mk))
	want := []string{"check", "check-fast", "e2e", "lint", "race"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A package.json's scripts are its "scripts" keys, sorted; JSON that is
// no package.json is an error, which check says as unread.
func TestPackageScriptsAreItsScriptKeys(t *testing.T) {
	t.Parallel()
	got, err := PackageScripts([]byte(`{"name":"acme","scripts":{"gates:fast":"x","gates":"y","build":"z"}}`))
	if err != nil || !slices.Equal(got, []string{"build", "gates", "gates:fast"}) {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := PackageScripts([]byte(`{"name":"acme"}`)); err != nil || len(got) != 0 {
		t.Errorf("no scripts: %q, %v", got, err)
	}
	if _, err := PackageScripts([]byte(`{"scripts":`)); err == nil {
		t.Error("broken JSON read as a package.json")
	}
}

// The 26 Oct incident: Bash(npm run gates*) on heavy-test also caught
// gates:docs, gates:fast and gates:grep, so light runs held the heavy
// slot. Check lists what each job catches, warns of the wide rule, of a
// script two jobs catch and of a gate no job catches, and an except
// takes a script out of its job (G-537).
//
// What it costs when this fails: a glob that catches more than its author
// meant goes unseen until a light run waits behind a heavy one.
func TestCatchesListsEachJobsScriptsAndWarns(t *testing.T) {
	t.Parallel()
	scripts := []Script{
		{"acme/web", "npm run build"}, {"acme/web", "npm run gates"}, {"acme/web", "npm run gates:docs"},
		{"acme/web", "npm run gates:fast"}, {"acme/web", "npm run test:e2e"},
		{"acme/api", "make check"}, {"acme/api", "make race"},
	}
	jobs := map[string]machine.Job{
		"heavy-test": {Slots: 1, Commands: []string{"Bash(npm run gates*)", "Bash(make race*)"}},
		"check":      {Slots: 2, Commands: []string{"Bash(npm run gates:fast*)", "Bash(make check*)"}},
		"idle":       {Slots: 1},
	}
	said, warn := Catches(jobs, scripts).Lines()
	wantSaid := []string{
		"check catches acme/web: npm run gates:fast; acme/api: make check",
		"heavy-test catches acme/web: npm run gates, npm run gates:docs, npm run gates:fast; acme/api: make race",
	}
	if !slices.Equal(said, wantSaid) {
		t.Errorf("said:\n%s\nwant:\n%s", strings.Join(said, "\n"), strings.Join(wantSaid, "\n"))
	}
	wantWarn := []string{
		"jobs.heavy-test: Bash(npm run gates*) catches 3 scripts of acme/web: npm run gates, npm run gates:docs, npm run gates:fast; an except leaves out one it should not hold",
		"acme/web's npm run gates:fast is caught by jobs check and heavy-test; a run of it waits for heavy-test",
		"acme/web's npm run test:e2e looks like a gate, and no job catches it",
	}
	if !slices.Equal(warn, wantWarn) {
		t.Errorf("warn:\n%s\nwant:\n%s", strings.Join(warn, "\n"), strings.Join(wantWarn, "\n"))
	}

	// The fix the ticket asks for: an except leaves gates:fast and
	// gates:docs to the light job, and the warnings go.
	heavy := jobs["heavy-test"]
	heavy.Except = []string{"Bash(npm run gates:fast*)", "Bash(npm run gates:docs*)"}
	jobs["heavy-test"] = heavy
	said, warn = Catches(jobs, scripts).Lines()
	if want := "heavy-test catches acme/web: npm run gates; acme/api: make race"; said[1] != want {
		t.Errorf("with except: %q, want %q", said[1], want)
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "test:e2e") {
		t.Errorf("with except, only the loose gate is left: %q", warn)
	}
}

// Two jobs of one pool wait in one queue, so a script both catch takes the
// same slots whichever it matches: no overlap is said. A job that catches
// nothing says so.
func TestAPooledOverlapIsNoWarning(t *testing.T) {
	t.Parallel()
	jobs := map[string]machine.Job{
		"a":    {Slots: 2, Pool: "heavy", Commands: []string{"Bash(make race*)"}},
		"b":    {Slots: 2, Pool: "heavy", Commands: []string{"Bash(make race)"}},
		"none": {Slots: 1, Commands: []string{"Bash(npm run nope*)"}},
	}
	said, warn := Catches(jobs, []Script{{"acme/api", "make race"}}).Lines()
	if len(warn) != 0 {
		t.Errorf("pooled overlap warned: %q", warn)
	}
	if !slices.Contains(said, "none catches none of the scripts read") {
		t.Errorf("said: %q", said)
	}
}

// Each repo's scripts are read through the reader handed in: a file the
// default branch does not hold declares nothing, and a repo whose files
// can't be read is said once, by repo and file, while the other repos are
// still read (R9).
func TestReadScriptsSaysAnUnreadRepoAndReadsTheRest(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"/c/web/package.json": `{"scripts":{"gates":"x"}}`,
		"/c/api/Makefile":     "race:\n\tgo test -race ./...\n",
		"/c/bad/package.json": `{"scripts":`,
	}
	show := func(_ context.Context, clone, file string) ([]byte, error) {
		if clone == "/c/gone" {
			return nil, errors.New("not a git repository")
		}
		if b, ok := files[clone+"/"+file]; ok {
			return []byte(b), nil
		}
		return nil, fmt.Errorf("git show: path %q: %w", file, fs.ErrNotExist)
	}
	got, unread := ReadScripts(context.Background(), show, []Repo{
		{"acme/web", "/c/web"}, {"acme/gone", "/c/gone"}, {"acme/api", "/c/api"}, {"acme/bad", "/c/bad"},
	})
	want := []Script{{"acme/web", "npm run gates"}, {"acme/api", "make race"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if len(unread) != 2 || unread[0].Repo != "acme/gone" || unread[0].Err.Error() != "package.json: not a git repository" ||
		unread[1].Repo != "acme/bad" || !strings.HasPrefix(unread[1].Err.Error(), "package.json: not JSON") {
		t.Errorf("unread: %q", unread)
	}
}

// A Makefile and a package.json are files skein did not write: neither
// reader panics on any bytes, and every target it names is one word.
func FuzzMakeTargets(f *testing.F) {
	f.Add([]byte("race check: build\n\tgo test\nX := 1\n"))
	f.Add([]byte("define X\na: b\nendef\nc:\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, tg := range MakeTargets(b) {
			if tg == "" || strings.ContainsAny(tg, " \t\r\n:") {
				t.Fatalf("target %q is not one word", tg)
			}
		}
	})
}

// FuzzPackageScripts: see FuzzMakeTargets.
func FuzzPackageScripts(f *testing.F) {
	f.Add([]byte(`{"scripts":{"gates":"x"}}`))
	f.Add([]byte(`{"scripts":null}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		names, err := PackageScripts(b)
		for _, n := range names {
			if err != nil || strings.TrimSpace(n) == "" || strings.ContainsAny(n, "\r\n") {
				t.Fatalf("name %q, err %v", n, err)
			}
		}
	})
}

// A build that wires no git reader lists no script and says each repo
// unread, once, whatever its agents; jobs with no commands read nothing.
func TestCatchingWithNoReaderSaysEachRepoUnread(t *testing.T) {
	t.Parallel()
	clones := func(yield func(agent, repo, main, hooks string) bool) {
		_ = yield("hub", "acme/hq", "/c/hq", "") && yield("builder-2", "acme/hq", "/c/hq", "") && yield("web", "acme/web", "/c/web", "")
	}
	js := map[string]machine.Job{"heavy-test": {Slots: 1, Commands: []string{"Bash(make race*)"}}}
	said, warn := Catching(context.Background(), nil, js, clones)
	if !slices.Equal(said, []string{"heavy-test catches none of the scripts read"}) || len(warn) != 2 ||
		warn[0] != "jobs: acme/hq's scripts can't be read at its default branch (this build wires no git reader), so they are not listed; the jobs still hold by their globs" {
		t.Errorf("said %q\nwarn %q", said, warn)
	}
	if said, warn := Catching(context.Background(), nil, map[string]machine.Job{"check": {Slots: 1}}, clones); said != nil || warn != nil {
		t.Errorf("no commands: %q %q", said, warn)
	}
}
