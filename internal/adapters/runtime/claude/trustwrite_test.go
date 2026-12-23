package claude

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// homeWith is a config home holding .claude.json with body, in a folder
// past its links: the writer names the file it resolved, so under a TMPDIR
// reached through a link the test's path and the code's are one string.
func homeWith(t *testing.T, body string) (Home, string) {
	t.Helper()
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, ".claude.json")
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return Home{Label: "work", Dir: dir}, path
}

func trusted(t *testing.T, h Home, root string) spec.Tri {
	t.Helper()
	got, err := Trusted(h, root)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Trust and Accept are two edits through one writer, replaceGlobal: each
// sets its one key and keeps every other as written, big numbers, the mode
// and no temp file left included, and makes the file where there is none.
// Accept writes nothing over a home that has accepted already or a file
// that is not Claude's JSON.
//
// What it costs when this fails: skein's write into Claude's own state file
// loses a key a person or a live session put there (#337, #572).
func TestTrustAndAcceptSetOneKeyAndKeepTheRest(t *testing.T) {
	for _, w := range []struct {
		name  string
		body  string
		write func(Home) error
		keeps []string
		set   func(*testing.T, Home) bool
		kept  func(*testing.T, Home) bool // what the file held before is still read the same
	}{
		{"trust", `{"numStartups": 41, "bigNumber": 12345678901234567890, "projects": {"/a": {"allowedTools": ["x"], "hasTrustDialogAccepted": true}, "/b": {"history": [1]}}}`,
			func(h Home) error { return Trust(h, "/b") }, []string{`"history"`},
			func(t *testing.T, h Home) bool { return trusted(t, h, "/b") == spec.Yes },
			func(t *testing.T, h Home) bool { return trusted(t, h, "/a") == spec.Yes }},
		{"accept", `{"numStartups": 41, "bigNumber": 12345678901234567890, "projects": {"/a": {"allowedTools": ["x"]}}}`,
			Accept, []string{`"bypassPermissionsModeAccepted": true`},
			func(t *testing.T, h Home) bool { return accepted(t, h, Bypass) == spec.Yes },
			func(*testing.T, Home) bool { return true }},
	} {
		h, path := homeWith(t, w.body)
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.write(h); err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
		b, _ := os.ReadFile(path) //nolint:errcheck // the test's own file
		for _, want := range append([]string{`"numStartups": 41`, `12345678901234567890`, `"allowedTools"`}, w.keeps...) {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s lacks %s:\n%s", w.name, want, b)
			}
		}
		if !w.set(t, h) || !w.kept(t, h) {
			t.Errorf("%s: not set, or what it held lost, after:\n%s", w.name, b)
		}
		if st, _ := os.Stat(path); st.Mode() != before.Mode() { //nolint:errcheck // the test's own file
			t.Errorf("%s: mode %v, want %v kept", w.name, st.Mode(), before.Mode())
		}
		if left, _ := filepath.Glob(filepath.Join(h.Dir, ".claude.json.skein-*")); len(left) != 0 { //nolint:errcheck // a fixed pattern
			t.Errorf("%s: temp files left: %v", w.name, left)
		}
		h, _ = homeWith(t, "")
		if err := w.write(h); err != nil || !w.set(t, h) {
			t.Errorf("%s: a home with no file: %v", w.name, err)
		}
	}

	const yes = `{"bypassPermissionsModeAccepted":true}`
	h, path := homeWith(t, yes)
	if err := Accept(h); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != yes { //nolint:errcheck // the test's own file
		t.Errorf("an accepted home was rewritten:\n%s", b)
	}
	for _, bad := range []string{`not json`, `null`} {
		h, path = homeWith(t, bad)
		if err := Accept(h); err == nil || !strings.Contains(err.Error(), "left as it is") {
			t.Errorf("%q: %v", bad, err)
		}
		if b, _ := os.ReadFile(path); string(b) != bad { //nolint:errcheck // the test's own file
			t.Errorf("%q was rewritten:\n%s", bad, b)
		}
	}
}

func TestTrustLeavesATrustedFolderAndAnUnreadableFileAlone(t *testing.T) {
	const yes = `{"projects":{"/a":{"hasTrustDialogAccepted":true}}}`
	h, path := homeWith(t, yes)
	if err := Trust(h, "/a"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != yes { //nolint:errcheck // the test's own file
		t.Errorf("a trusted folder rewrote the file:\n%s", b)
	}
	for _, bad := range []string{`not json`, `{"projects": [1]}`, `{"projects": {"/a": 3}}`, `null`, `{"projects": null}`, `{"projects": {"/a": null}}`} {
		h, path := homeWith(t, bad)
		if err := Trust(h, "/a"); err == nil || !strings.Contains(err.Error(), "left as it is") {
			t.Errorf("%q: error %v", bad, err)
		}
		if b, _ := os.ReadFile(path); string(b) != bad { //nolint:errcheck // the test's own file
			t.Errorf("%q was rewritten:\n%s", bad, b)
		}
	}
}

// A live session writing the file between skein's read and its write wins
// the race, for Trust and for Accept alike: go-files write.File's IfHolds
// finds the file no longer holds what skein read, skein reads again, and
// refuses by name after three, saying what it was doing, with the file as
// the racer left it. The window from go-files' last look to
// its rename is go-files' own to test.
//
// What it costs when this fails: a live session's keys are overwritten, or a
// start goes on thinking the trust or the acceptance was recorded.
func TestTrustAndAcceptReadAgainWhenTheFileMovesAndRefuseAfterThree(t *testing.T) {
	t.Cleanup(func() { afterRead = func() {} })
	for _, w := range []struct {
		name, body, racer, doing string
		write                    func(Home) error
		set                      func(*testing.T, Home) spec.Tri
		racerKept                func(*testing.T, Home, []byte) bool
	}{
		{"trust", `{"projects":{}}`, `{"projects":{"/other":{"hasTrustDialogAccepted":true}}, "n":1}`, "trusted /a",
			func(h Home) error { return Trust(h, "/a") },
			func(t *testing.T, h Home) spec.Tri { return trusted(t, h, "/a") },
			func(t *testing.T, h Home, _ []byte) bool { return trusted(t, h, "/other") == spec.Yes }},
		{"accept", `{"n":0}`, `{"n":1, "racer": true}`, "recorded the bypassPermissions acceptance",
			Accept,
			func(t *testing.T, h Home) spec.Tri { return accepted(t, h, Bypass) },
			func(_ *testing.T, _ Home, b []byte) bool { return strings.Contains(string(b), `"racer": true`) }},
	} {
		h, path := homeWith(t, w.body)
		n := 0
		afterRead = func() {
			n++
			if n <= 1 {
				_ = os.WriteFile(path, []byte(w.racer), 0o600) //nolint:errcheck // a racing writer
			}
		}
		if err := w.write(h); err != nil || n != 2 {
			t.Fatalf("%s, one lost race: %v after %d attempts", w.name, err, n)
		}
		b, _ := os.ReadFile(path) //nolint:errcheck // the test's own file
		if w.set(t, h) != spec.Yes || !w.racerKept(t, h, b) {
			t.Errorf("%s: the racer's key or skein's is missing:\n%s", w.name, b)
		}

		h, path = homeWith(t, w.body)
		n = 0
		afterRead = func() {
			n++
			_ = os.WriteFile(path, []byte(strings.Repeat(" ", n)+w.body), 0o600) //nolint:errcheck // a racing writer
		}
		err := w.write(h)
		if err == nil || !strings.Contains(err.Error(), "changed under skein 3 times") || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), w.doing) || n != 3 {
			t.Fatalf("%s, three lost races: %v after %d", w.name, err, n)
		}
		if w.set(t, h) != spec.No {
			t.Errorf("%s: a refused write set its key", w.name)
		}
	}
}

func TestClaudeTrustNeedsTheHomeAndAnUntrustedRepository(t *testing.T) {
	h, _ := homeWith(t, `{"projects":{}}`)
	repo, _ := tempRepo(t)
	if root, err := (&Claude{Homes: []Home{h}}).Trust(context.Background(), "work", repo); root != "" || !errors.Is(err, ErrNoGit) {
		t.Errorf("no Git to read the root: %q, %v, want nothing trusted and ErrNoGit", root, err)
	}
	c := &Claude{Homes: []Home{h}, Git: gitread.DefaultBranch{}}
	if root, err := c.Trust(context.Background(), "other", t.TempDir()); root != "" || err != nil {
		t.Errorf("a home that is not there: %q, %v", root, err)
	}
}

// A folder in no repository, as an instance's own folder under the agents
// folder is, is trusted by its own key, its links followed, once:
// the key Claude looks up for it, as for an added directory. The plan's
// line reads the same folder through UntrustedIn; status reads none, since
// a start trusts it first.
//
// What it costs when this fails: every instance start sits at Claude's
// trust dialog, which nobody answers at night.
func TestTrustTrustsAFolderInNoRepositoryByItsOwnKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, _ := homeWith(t, `{"projects":{}}`)
	c := &Claude{Homes: []Home{h}, Git: gitread.DefaultBranch{}}
	dir := isolate.TempDir(t)
	if got := UntrustedIn(ctx, c.Git, []Home{h}, "work", dir); got != dir {
		t.Errorf("the plan reads %q as untrusted, want %q", got, dir)
	}
	if got := Untrusted(ctx, c.Git, []Home{h}, dir); got != "" {
		t.Errorf("status reads %q as waiting on a person", got)
	}
	if root, err := c.Trust(ctx, "work", dir); root != dir || err != nil {
		t.Fatalf("a folder in no repository: %q, %v, want %q trusted", root, err, dir)
	}
	if trusted(t, h, dir) != spec.Yes {
		t.Error("the folder is not trusted in the file")
	}
	if root, err := c.Trust(ctx, "work", dir); root != "" || err != nil {
		t.Errorf("a trusted folder is left alone: %q, %v", root, err)
	}
}

// A home with no .claude.json has trusted nothing and accepted nothing: the
// plan says it trusts the repository first, as it does for {}, and the apply
// writes the file. A file that holds null is the one refusal. Trusted and
// Accepted read the missing file the same way, and the plan and the apply
// agree on every body.
//
// What it costs when this fails: a fresh home reads as unread, so its agent
// starts at Claude's trust dialog, which nobody answers at night, while
// acceptance treats the same missing file as writable.
func TestAMissingGlobalFileIsNotTrustedAndNotAcceptedTheSameAsAnEmptyObject(t *testing.T) {
	ctx := context.Background()
	repo, root := tempRepo(t)
	cases := []struct {
		name, body string
		refused    bool
	}{
		{"missing", "", false},
		{"empty object", "{}", false},
		{"null", "null", true},
		{"an object", `{"n":1}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, path := homeWith(t, c.body)
			cl := claudeAt("2.1.312", h)
			if got := Untrusted(ctx, gitread.DefaultBranch{}, []Home{h}, repo); got != root {
				t.Errorf("a home that trusts nothing: %q, want %q", got, root)
			}
			wantNo(t, h, root)
			say, why := cl.Unaccepted(ctx, "work", Bypass), cl.WriteRefusal("work")
			gotRoot, terr := cl.Trust(ctx, "work", repo)
			if c.refused {
				if why == "" || terr == nil || !strings.Contains(say, "this start is refused") {
					t.Errorf("plan %q / %q, apply %v", say, why, terr)
				}
				return
			}
			if why != "" || terr != nil || gotRoot != root || !strings.Contains(say, "records it first") {
				t.Errorf("plan %q / %q, apply %q %v", say, why, gotRoot, terr)
			}
			if tri := trusted(t, h, root); tri != spec.Yes {
				t.Errorf("after the apply: %v", tri)
			}
			if _, err := os.Stat(path); err != nil {
				t.Errorf("no file written: %v", err)
			}
		})
	}
}

// tempRepo is a new repository and its root with symlinks resolved.
func tempRepo(t *testing.T) (repo, root string) {
	t.Helper()
	repo = t.TempDir()
	initRepo := exec.Command("git", "init", "-q", repo)
	initRepo.Env = testkit.Clean(os.Environ())
	if out, err := initRepo.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	return repo, root
}

// wantNo is that h trusts root no and has accepted Bypass no, unread by neither.
func wantNo(t *testing.T, h Home, root string) {
	t.Helper()
	if tri, err := Trusted(h, root); err != nil || tri != spec.No {
		t.Errorf("Trusted: %v, %v; want No", tri, err)
	}
	if tri, err := Accepted(h, Bypass); err != nil || tri != spec.No {
		t.Errorf("Accepted: %v, %v; want No", tri, err)
	}
}

// TrustAdded trusts the folder Claude looks up for an added directory: the
// root of its repository, or the folder itself where it is in none (the
// agent's scratch), once, and nothing where a home or a trust covers it.
//
// What it costs when this fails: a fresh start sits at Claude's "Adding a new
// directory" prompt for the roster's clone or the scratch.
func TestTrustAddedTrustsAFolderInNoRepositoryAndARepositoryRootOnce(t *testing.T) {
	ctx := context.Background()
	h, _ := homeWith(t, `{"projects":{}}`)
	c := &Claude{Homes: []Home{h}, Git: gitread.DefaultBranch{}}
	scratch := t.TempDir()
	scratch, _ = filepath.EvalSymlinks(scratch)
	if key, err := c.TrustAdded(ctx, "work", scratch); key != scratch || err != nil {
		t.Fatalf("a folder in no repository: %q, %v", key, err)
	}
	if trusted(t, h, scratch) != spec.Yes {
		t.Error("scratch is not trusted in the file")
	}
	if key, err := c.TrustAdded(ctx, "work", scratch); key != "" || err != nil {
		t.Errorf("a trusted folder is left alone: %q, %v", key, err)
	}
	repo, _ := tempRepo(t)
	sub := filepath.Join(repo, "docs")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	root, _ := c.Git.Root(ctx, sub)
	if key, err := c.TrustAdded(ctx, "work", sub); key != root || err != nil || trusted(t, h, root) != spec.Yes {
		t.Errorf("a folder in a repository trusts its root: %q, %v, want %q", key, err, root)
	}
	if key, err := c.TrustAdded(ctx, "other", t.TempDir()); key != "" || err != nil {
		t.Errorf("a home that is not there: %q, %v", key, err)
	}
}

// A file that was absent when skein read it is made only while it still is:
// a session that makes it first wins, and skein reads that file and adds its
// key to it, keeping the session's (write.NoReplace).
//
// What it costs when this fails: a .claude.json a live session made a moment
// before is replaced by skein's, and its keys are lost.
func TestAnAbsentFileIsMadeOnceAndARacerWhoMadeItFirstKeepsItsKeys(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's afterRead
	t.Cleanup(func() { afterRead = func() {} })
	h, path := homeWith(t, "")
	n := 0
	afterRead = func() {
		n++
		if n == 1 {
			_ = os.WriteFile(path, []byte(`{"projects":{"/other":{"hasTrustDialogAccepted":true}}}`), 0o600)
		}
	}
	if err := Trust(h, "/a"); err != nil || n != 2 {
		t.Fatalf("one lost race to a maker: %v after %d attempts", err, n)
	}
	if trusted(t, h, "/a") != spec.Yes || trusted(t, h, "/other") != spec.Yes {
		b, _ := os.ReadFile(path)
		t.Errorf("the maker's key or skein's is missing:\n%s", b)
	}

	h, path = homeWith(t, "")
	afterRead = func() {}
	if err := Trust(h, "/a"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 || trusted(t, h, "/a") != spec.Yes {
		t.Errorf("an absent file made: %v %v", fi, err)
	}
}

// A .claude.json that is a link to nothing is refused by name, and the link
// stays: skein neither writes through it nor reports a race it did not have.
//
// What it costs when this fails: a person's link into their dotfiles is
// replaced by a plain file, or a start says a live session is writing a file
// that is not there.
func TestALinkToNothingIsRefusedByName(t *testing.T) {
	t.Parallel()
	h, path := homeWith(t, "")
	if err := os.Symlink(filepath.Join(h.Dir, "gone", ".claude.json"), path); err != nil {
		t.Fatal(err)
	}
	err := Trust(h, "/a")
	if err == nil || !strings.Contains(err.Error(), "a link to nothing") || !strings.Contains(err.Error(), path) {
		t.Fatalf("a link to nothing: %v", err)
	}
	if fi, lerr := os.Lstat(path); lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", fi, lerr)
	}
}
