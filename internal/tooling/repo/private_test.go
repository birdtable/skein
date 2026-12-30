package repo

// R7: the engine names no project. skein's code, docs, fixtures and templates
// describe the tool, never the project, machine or people it was first built
// for. Examples use made-up values (a project called acme, a host called box,
// example.com, 192.0.2.x). This holds every tracked file to that, this one
// included, in two halves:
//
//   - hatch names, over a list kept outside the tree: the floor of digests and
//     SKEIN_R7_ROSTER's names (internal/tooling/r7names), with the exceptions
//     in names-exceptions, one stanza per file;
//   - gitleaks, with .gitleaks.toml's rules for a home folder, a tailnet and a
//     home address (gitleaksr7_test.go), which task secrets-history runs.

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/r7names"
)

// rosterVar names a real skein.toml outside this repo whose names no tracked
// file may hold (D16). isolate keeps it for the tests (Q-67).
const rosterVar = "SKEIN_R7_ROSTER"

// root is the repository's top, absolute.
func root(t *testing.T) string {
	t.Helper()
	r, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// r7List is the list R7 checks the tree with: the floor, and the roster's
// names when SKEIN_R7_ROSTER names one. Set and unreadable fails, never
// skips: a guard that can't read its list refuses (R4's rule, applied to the
// guard).
func r7List(t *testing.T) []string {
	t.Helper()
	list := r7names.Floor()
	if path := os.Getenv(rosterVar); path != "" {
		names, err := r7names.Read(path, r7names.OwnModule(filepath.Join(root(t), "go.mod")))
		if err != nil {
			t.Fatalf("%s: %v", rosterVar, err)
		}
		if len(names) == 0 {
			t.Fatalf("%s names %s, which holds no name long enough to check", rosterVar, path)
		}
		list = append(list, r7names.Lines(names)...)
	}
	return list
}

// r7Args are hatch names' surfaces over this clone: every tracked file, and
// the branch and the commits past origin/main where the clone has it.
func r7Args(t *testing.T) []string {
	t.Helper()
	// a copy the run writes: hatch refuses an exceptions file another account owns, as the checkout
	// is on a hosted Windows runner
	exceptions := filepath.Join(isolate.TempDir(t), "names-exceptions")
	if err := os.WriteFile(exceptions, []byte(readRepoFile(t, "names-exceptions")), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--exceptions", exceptions, "--tree"}
	if _, code := isolate.Exec(t, root(t), hostFreeEnv(), "", "git", "rev-parse", "-q", "--verify", "origin/main^{commit}"); code == 0 {
		args = append(args, "--branch", "--base", "origin/main")
	}
	return args
}

// treeScan is hatch names' answer over this clone's tree, read once a run:
// the scan is the package's slowest step, and hard rule 11 and the
// private test ask it the same question. Only a scan that ran to its end is
// kept, so one stopped by a failed test is run again, never read as clean.
var treeScan struct { //nolint:gochecknoglobals // one scan a run, shared by the two tests that read it
	sync.Mutex
	done bool
	out  string
	code int
}

// scanTree is hatch names over every tracked file, the branch and the
// commits past origin/main: its output and exit code.
func scanTree(t *testing.T) (string, int) {
	t.Helper()
	treeScan.Lock()
	defer treeScan.Unlock()
	if !treeScan.done {
		out, code := hatchNames(t, root(t), r7List(t), "", r7Args(t)...)
		treeScan.out, treeScan.code = pastIdentity(out, code)
		treeScan.done = true
	}
	return treeScan.out, treeScan.code
}

// identityLine is a finding in who a commit is by, and tally the line that counts the findings.
var (
	identityLine = regexp.MustCompile(`(?m)^commit [0-9a-f]+: header (?:author|committer):\d+: <name>\n?`)
	tally        = regexp.MustCompile(`^hatch names: \d+ finding\(s\)$`)
)

// pastIdentity is hatch names' answer without its findings in a commit's author
// and committer. hatch reads both since v0.25.0 and takes no exception for them,
// and a person who builds skein signs their own commits: R7 is over what the
// repo says, and git publishes who wrote it either way. Every other finding, a
// commit's message and the lines it adds among them, stays, and so does any
// other exit.
func pastIdentity(out string, code int) (string, int) {
	left := strings.TrimSpace(identityLine.ReplaceAllString(out, ""))
	if code == 1 && left != strings.TrimSpace(out) && tally.MatchString(left) {
		return "no name found past the commits' authors and committers", 0
	}
	return out, code
}

// A listed name in a commit's author or committer passes, and the same name in
// its message, or in a line it adds, is a finding still.
//
// What it costs when this fails: nobody whose name is on R7's list can commit to
// skein, or a private name in a pushed message goes by with their own.
func TestACommitsOwnAuthorIsNoPrivateName(t *testing.T) {
	t.Parallel()
	name := plant("zz~host")
	for _, c := range []struct {
		where, subject, body string
		code                 int
	}{
		{"the author alone", "a page", "nothing here\n", 0},
		{"the message too", "a page for " + name, "nothing here\n", 1},
		{"an added line too", "a page", "runs on " + name + "\n", 1},
	} {
		dir := isolate.TempDir(t)
		commit := func(author, subject string) {
			git(t, dir, "add", "-A")
			git(t, dir, "-c", "user.name="+author, "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", subject)
		}
		git(t, dir, "init", "-q", "-b", "main")
		commit("someone", "the base")
		git(t, dir, "tag", "base")
		if err := os.WriteFile(filepath.Join(dir, "page.md"), []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		commit(name, c.subject)
		raw, rawCode := hatchNames(t, dir, r7names.Lines([]r7names.Name{{Words: []string{name}}}), "", "--base", "base")
		if rawCode != 1 || !strings.Contains(raw, "header author:1: <name>") {
			t.Fatalf("%s: hatch names did not read the author (exit %d):\n%s", c.where, rawCode, raw)
		}
		if out, code := pastIdentity(raw, rawCode); code != c.code {
			t.Errorf("%s: exit %d, want %d:\n%s", c.where, code, c.code, out)
		}
	}
}

// What it costs when this fails: the README, a guide or a picture tells a
// stranger about somebody's home network, and the docs read as one person's
// notes instead of a description of the tool.
func TestNoTrackedFileNamesAPrivateMachineOrPerson(t *testing.T) {
	t.Parallel()
	out, code := scanTree(t)
	if code != 0 || !strings.Contains(out, "no name found") {
		t.Errorf("hatch names found a private name, or could not check (exit %d):\n%s", code, out)
	}
}

// A name planted in a tracked file is found, the made-up zzhost here, and an
// exception no file needs is a finding, so names-exceptions cannot outlive
// its reasons.
func TestHatchFindsAPlantedRosterWordAndAnUnusedException(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	files := map[string]string{"README.md": plant("Runs on zz~host, the server at home.\n"), "LICENSE": "Copyright (c) 2026 a holder\n"}
	for f, body := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", ".")
	list := r7names.Lines([]r7names.Name{{Words: []string{plant("zz~host")}}})
	out, code := hatchNames(t, dir, list, "", "--tree")
	if code != 1 || !strings.Contains(out, "README.md:1:") {
		t.Errorf("a planted name in README.md was let through (exit %d):\n%s", code, out)
	}
	ex := filepath.Join(dir, "names-exceptions")
	if err := os.WriteFile(ex, []byte("file: LICENSE\nwhat: "+r7names.RosterName+"\nwhy: a test's\n\nfile: README.md\nwhat: "+r7names.RosterName+"\nwhy: a test's\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = hatchNames(t, dir, list, "", "--tree", "--exceptions", ex)
	if code != 1 || !strings.Contains(out, "nothing in the tree used this exception") || strings.Contains(out, "README.md:1:") {
		t.Errorf("an unused exception was not a finding, or a used one did not hold (exit %d):\n%s", code, out)
	}
}

// The list's lines are hatch's own: a word's line is what hatch names hash
// --letters makes of it.
func TestTheListLinesAreHatchsOwn(t *testing.T) {
	t.Parallel()
	word := plant("zz~host")
	out, code := isolate.Exec(t, "", hostFreeEnv(), word+"\n", hatch(t), "names", "hash", "--letters")
	if code != 0 {
		t.Fatalf("hatch names hash: exit %d\n%s", code, out)
	}
	line := r7names.Lines([]r7names.Name{{Words: []string{word}}})[0]
	if want := strings.TrimSpace(out); !strings.HasPrefix(line, want+" ") {
		t.Errorf("the list writes %q for a word hatch hashes as %q", line, want)
	}
}

// found is whether hatch names finds a name of list in text.
func found(t *testing.T, list []string, text string) bool {
	t.Helper()
	out, code := hatchNames(t, root(t), list, text, "--stdin")
	if code > 1 {
		t.Fatalf("hatch names --stdin could not check (exit %d):\n%s", code, out)
	}
	return code == 1
}

// T-30, the provider: a roster outside the repo gives its project, every
// repo's owner and name and its [r7] words, drops the common ones, and each
// is found when planted, at its own splits. A missing roster fails.
func TestARosterOutsideTheRepoGivesTheWords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skein.toml")
	body := "project = \"zzproj\"\n[phase]\nrepo = \"zzowner/fleet\"\n[[agent]]\nname = \"hub\"\nrepo = \"zzowner/zz-repo\"\n[r7]\nwords = [\"Zz-Person\", \"hub\"]\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	names, err := r7names.Read(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	var words, repos []string
	for _, n := range names {
		if n.Repo {
			repos = append(repos, n.Joined())
		} else {
			words = append(words, n.Joined())
		}
	}
	slices.Sort(words)
	if !slices.Equal(words, []string{"zzowner", "zzperson", "zzproj"}) || !slices.Equal(repos, []string{"zzrepo"}) {
		t.Fatalf("words %v, repos %v", words, repos)
	}
	list := r7names.Lines(names)
	for _, form := range []string{"zzproj", "ZZPROJ", "zzowner/x", "zz person", "zz-person", "zz_person", "zz.person", "ZzPerson", "xzzpersonx", "zz-repo", "zzrepo", "ZzRepo"} {
		if !found(t, list, "see "+form) {
			t.Errorf("%q was let through", form)
		}
	}
	if found(t, list, "a zz repo is two words") {
		t.Error("two ordinary words were taken for a repo")
	}
	if _, err := r7names.Read(filepath.Join(t.TempDir(), "missing.toml"), nil); err == nil {
		t.Error("a missing roster was read")
	}
}

// A repo a roster names outside its agents, in a kind's table, a team's
// repos list or a worktree's folder, is a name too. The names are made up, in
// the shape #445's real ones had: a hyphenated web repo, an adapter and a
// service. The worktree's own folder, an agent's name, is none, and the repo
// the engine is built in, named by a roster's `repos`, is left out.
func TestARosterNamesRepoWordsWhereverItWritesThem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skein.toml")
	body := `project = "acme"
[kinds.builder]
repo = "zzowner/zz-web"
[team.shop]
repos = ["zzowner/zz-adapter", "birdtable/skein", "*"]
[[agent]]
name = "hub"
repo = "zzowner/fleet"
dir = "~/.superset/worktrees/zz-model/zz-steward-7e0540a0"
[defaults]
add_dirs = ["repos/zzowner/zz-docs"]
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	names, err := r7names.Read(path, r7names.OwnModule(filepath.Join(root(t), "go.mod")))
	if err != nil {
		t.Fatal(err)
	}
	var joined []string
	for _, n := range names {
		joined = append(joined, n.Joined())
	}
	list := r7names.Lines(names)
	for _, w := range []string{"zzweb", "zzadapter", "zzmodel", "zzdocs"} {
		if !slices.Contains(joined, w) {
			t.Errorf("%s is no repo of the roster: %v", w, joined)
		}
		if !found(t, list, "see "+w[:2]+"-"+w[2:]+"#60") {
			t.Errorf("%s was let through", w)
		}
	}
	if !slices.Contains(joined, "zzowner") {
		t.Errorf("the owner is no name of the roster: %v", joined)
	}
	for _, w := range joined {
		if strings.Contains(w, "steward") || strings.Contains(w, "7e0540a0") || strings.Contains(w, "superset") || w == "birdtable" || w == "skein" {
			t.Errorf("%q is a worktree, a hash, a place or this engine, not a name", w)
		}
	}
}

// plant takes the ~ out of s. A ~ splits a value this file has to hold, so
// that the guard, reading this file too, does not find it here.
func plant(s string) string { return strings.ReplaceAll(s, "~", "") }
