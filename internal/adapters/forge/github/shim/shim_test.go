package shim

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestOfSaysWhatAGhCallAsks holds the one reading of gh's arguments: which
// API a call reaches, whether it writes, whether that makes something and in
// one request, with its text on stdin or not, and whether it watches.
func TestOfSaysWhatAGhCallAsks(t *testing.T) {
	t.Parallel()
	rest, graphql := spec.ForgeREST, spec.ForgeGraphQL
	for _, c := range []struct {
		args []string
		want spec.ForgeCall
	}{
		{[]string{"api", "repos/acme/app/issues/1"}, spec.ForgeCall{API: rest}},
		{[]string{"api", "--cache", "60s", "repos/acme/app/pulls"}, spec.ForgeCall{API: rest}},
		{[]string{"api", "-H", "Accept: x", "repos/acme/app"}, spec.ForgeCall{API: rest}},
		{[]string{"api", "graphql", "-f", "query=x"}, spec.ForgeCall{API: graphql, Write: true}},
		{[]string{"api", "-X", "GET", "graphql", "-f", "query=x"}, spec.ForgeCall{API: graphql}},
		{[]string{"api", "--method=PATCH", "repos/acme/app/issues/1"}, spec.ForgeCall{API: rest, Write: true}},
		{[]string{"api", "repos/acme/app/issues/1/comments", "-f", "body=hi"}, spec.ForgeCall{API: rest, Write: true, Create: true, Once: true}},
		{[]string{"api", "repos/acme/app/issues", "--input", "-"}, spec.ForgeCall{API: rest, Write: true, Create: true, Once: true, Stdin: true}},
		{[]string{"api", "repos/acme/app/issues/1/comments", "-F", "body=@-"}, spec.ForgeCall{API: rest, Write: true, Create: true, Once: true, Stdin: true}},
		{[]string{"api", "-q", ".state", "repos/acme/app/issues/1"}, spec.ForgeCall{API: rest}},
		{[]string{"issue", "view", "1"}, spec.ForgeCall{API: graphql}},
		{[]string{"pr", "comment", "1", "--body", "x"}, spec.ForgeCall{API: graphql, Write: true, Create: true, Once: true}},
		{[]string{"pr", "comment", "1", "--body-file=-"}, spec.ForgeCall{API: graphql, Write: true, Create: true, Once: true, Stdin: true}},
		{[]string{"pr", "comment", "1", "--edit-last", "-b", "x"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"issue", "create", "--title", "x"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"issue", "create", "-t", "x", "-b", "- a list"}, spec.ForgeCall{API: graphql, Write: true, Create: true, Once: true}},
		{[]string{"issue", "create", "-t", "x", "-b", "y", "--label", "bug"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"pr", "create", "--fill", "--draft"}, spec.ForgeCall{API: graphql, Write: true, Create: true, Once: true}},
		{[]string{"pr", "create", "--fill", "-r", "hub"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"release", "create", "v1", "-t", "x", "-b", "y"}, spec.ForgeCall{API: rest, Write: true, Create: true}},
		{[]string{"pr", "review", "1", "--approve"}, spec.ForgeCall{API: graphql, Write: true, Create: true, Once: true}},
		{[]string{"pr", "merge", "1"}, spec.ForgeCall{API: graphql, Write: true}},
		{[]string{"issue", "close", "1"}, spec.ForgeCall{API: graphql, Write: true}},
		{[]string{"issue", "close", "1", "--comment=done"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"api", "-X", "DELETE", "repos/acme/app/issues/comments/1"}, spec.ForgeCall{API: rest, Write: true}},
		{[]string{"api", "-XDELETE", "repos/acme/app/issues/comments/1"}, spec.ForgeCall{API: rest, Write: true}},
		{[]string{"api", "-XPUT", "repos/acme/app/subscription"}, spec.ForgeCall{API: rest, Write: true}},
		{[]string{"api", "-XPOST", "repos/acme/app/issues"}, spec.ForgeCall{API: rest, Write: true, Create: true, Once: true}},
		{[]string{"api", "-iXDELETE", "repos/acme/app/issues/comments/1"}, spec.ForgeCall{API: rest, Write: true}},
		{[]string{"api", "-XGET", "repos/acme/app/issues", "-fstate=all"}, spec.ForgeCall{API: rest}},
		{[]string{"api", "repos/acme/app/issues/1/comments", "-fbody=x"}, spec.ForgeCall{API: rest, Write: true, Create: true, Once: true}},
		{[]string{"api", "-Fn=1", "repos/acme/app/issues"}, spec.ForgeCall{API: rest, Write: true, Create: true, Once: true}},
		{[]string{"api", "repos/acme/app/issues/1/comments", "-Fbody=@-"}, spec.ForgeCall{API: rest, Write: true, Create: true, Once: true, Stdin: true}},
		{[]string{"api", "graphql", "-fquery=mutation { addComment }"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"pr", "-R", "acme/app", "merge", "1"}, spec.ForgeCall{API: graphql, Write: true}},
		{[]string{"-R", "acme/app", "pr", "merge", "1"}, spec.ForgeCall{API: graphql, Write: true}},
		{[]string{"pr", "--repo=acme/app", "comment", "1", "-b", "x"}, spec.ForgeCall{API: graphql, Write: true, Create: true, Once: true}},
		{[]string{"issue", "-Racme/app", "close", "1"}, spec.ForgeCall{API: graphql, Write: true}},
		{[]string{"run", "-R", "acme/app", "watch", "123"}, spec.ForgeCall{API: rest, Watch: true}},
		{[]string{"pr", "-R", "acme/app", "view", "1"}, spec.ForgeCall{API: graphql}},
		{[]string{"api", "graphql", "-f", "query=mutation { addComment }"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"api", "graphql", "--raw-field=query=mutation { addComment }"}, spec.ForgeCall{API: graphql, Write: true, Create: true}},
		{[]string{"pr", "checks", "1", "--watch"}, spec.ForgeCall{API: graphql, Watch: true}},
		{[]string{"run", "watch", "123"}, spec.ForgeCall{API: rest, Watch: true}},
		{[]string{"pr", "checks", "1", "--interval=5"}, spec.ForgeCall{API: graphql, Watch: true}},
		{[]string{"run", "view", "123"}, spec.ForgeCall{API: rest}},
		{[]string{"workflow", "run", "release.yml"}, spec.ForgeCall{API: rest, Write: true}},
		{nil, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"auth", "token"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"auth", "git-credential", "get"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"config", "get", "git_protocol"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"alias", "list"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"completion", "-s", "bash"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"help", "pr"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"version"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"--version"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"pr", "create", "--help"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"api", "--help"}, spec.ForgeCall{API: rest, Local: true}},
		{[]string{"auth", "status"}, spec.ForgeCall{API: rest}},
		{[]string{"repo", "clone", "acme/app", "--", "--help"}, spec.ForgeCall{API: graphql}},
	} {
		if got := (CLI{}).Of(c.args); got != c.want {
			t.Errorf("Of(%q) = %+v, want %+v", c.args, got, c.want)
		}
	}
}

// TestRealIsTheFirstGhPastTheShim: the shim runs the first gh on the PATH
// that is not a link to skein, and none past it is ErrNoGH, never itself.
func TestRealIsTheFirstGhPastTheShim(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	self := filepath.Join(dir, "skein")
	shims, bin := filepath.Join(dir, "shims"), filepath.Join(dir, "bin")
	for _, d := range []string{shims, bin} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{self, filepath.Join(bin, Name())} {
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(self, filepath.Join(shims, Name())); err != nil {
		t.Fatal(err)
	}
	self, err := filepath.EvalSymlinks(self)
	if err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.ListSeparator)
	got, err := realIn(filepath.Join(dir, "none")+sep+shims+sep+bin, self, lookIn)
	if want := mustEval(t, filepath.Join(bin, Name())); err != nil || mustEval(t, got) != want {
		t.Errorf("realIn = %q, %v, want the gh in %s", got, err, bin)
	}
	if got, err := realIn(shims, self, lookIn); !errors.Is(err, ErrNoGH) {
		t.Errorf("a PATH with only the shim = %q, %v, want ErrNoGH", got, err)
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestLinkMakesTheShimOnceAndKeepsWhatIsNotSkeins: Link makes dir/gh, a
// link to skein, makes a link to an older skein again, and refuses a gh
// that is no link of skein's rather than remove it.
func TestLinkMakesTheShimOnceAndKeepsWhatIsNotSkeins(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "bin")
	self, old := filepath.Join(t.TempDir(), "skein"), filepath.Join(t.TempDir(), "skein-old")
	if err := linkIn(dir, old); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := linkIn(dir, self); err != nil {
			t.Fatal(err)
		}
		if to, err := os.Readlink(filepath.Join(dir, Name())); err != nil || to != self {
			t.Fatalf("the link = %q, %v, want %s", to, err, self)
		}
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, Name()), []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := linkIn(other, self); err == nil {
		t.Error("Link replaced a gh that is not skein's link")
	}
}

// TestCachedAddsACacheToARestReadOnly: a gh api GET of the REST API gets
// --cache, so a loop re-reads gh's own cache; a write, a GraphQL call,
// another command, a call with its own --cache, or no ttl is left as it is.
//
// What it costs when this fails: a poll loop spends one call of the shared
// quota a turn, or a write is answered from a cache.
func TestCachedAddsACacheToARestReadOnly(t *testing.T) {
	t.Parallel()
	read := []string{"api", "repos/acme/app/actions/runs/1", "-q", ".status"}
	if got := strings.Join((CLI{}).Cached(read, time.Minute), " "); got != "api --cache 1m0s repos/acme/app/actions/runs/1 -q .status" {
		t.Errorf("a REST read: %q", got)
	}
	for _, args := range [][]string{
		{"api", "-X", "POST", "repos/acme/app/issues"},
		{"api", "-XDELETE", "repos/acme/app/issues/comments/1"},
		{"api", "repos/acme/app/issues/1/comments", "-fbody=x"},
		{"api", "repos/acme/app/issues/1/comments", "-f", "body=hi"},
		{"api", "graphql", "-f", "query=x"},
		{"api", "--cache=5m", "repos/acme/app"},
		{"pr", "view", "1"},
	} {
		if got := (CLI{}).Cached(args, time.Minute); strings.Join(got, " ") != strings.Join(args, " ") {
			t.Errorf("Cached(%q) = %q, want it as it is", args, got)
		}
	}
	if got := (CLI{}).Cached(read, 0); len(got) != len(read) {
		t.Errorf("no ttl: %q", got)
	}
}

// The shim is named so that the system runs it: gh, as this system names a
// program's file, in any folder. A program started by that name was started
// through it, and one of another name was not.
//
// What it costs when this fails: on a system that runs a file by its suffix
// the shim is a file named gh that nothing can run, every agent's gh is the
// real one, and no call of the forge is counted.
func TestTheShimIsNamedAsThisSystemNamesAProgram(t *testing.T) {
	t.Parallel()
	if want := proc.LocalFileName("gh"); Name() != want {
		t.Errorf("the shim is %q, want %q", Name(), want)
	}
	for arg0, want := range map[string]bool{
		"gh": true, Name(): true, filepath.Join("shims", Name()): true,
		proc.LocalFileName("skein"): false, "gh-dash": false, "": false,
	} {
		if Started(arg0) != want {
			t.Errorf("Started(%q) = %v", arg0, !want)
		}
	}
}

// Where the account may make no link the shim is a second name of the
// binary's own file, marked as skein's: made once, made again for a skein
// since replaced, never over a gh that is not skein's, and never taken for
// the real gh.
//
// What it costs when this fails: on a system that refuses an account a
// link, no shim is made and no call is counted; or a stale shim runs a
// skein that is gone; or the shim runs itself until the system stops it.
func TestWhereNoLinkMayBeMadeTheShimIsASecondNameOfTheBinary(t *testing.T) {
	t.Parallel()
	refused := func(string, string) error { return errors.New("a link may not be made here") }
	root := isolate.TempDir(t)
	dir := filepath.Join(root, "shims")
	self, next := filepath.Join(root, "skein"), filepath.Join(root, "skein-next")
	for f, body := range map[string]string{self: "one", next: "two"} {
		if err := os.WriteFile(f, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	at := filepath.Join(dir, Name())
	for range 2 {
		if err := linkWith(dir, self, refused); err != nil {
			t.Fatal(err)
		}
		if !sameFile(at, self) {
			t.Fatalf("%s is not a second name of %s", at, self)
		}
	}
	if _, err := os.Readlink(at); err == nil {
		t.Error("the shim is a link, though none could be made")
	}
	if got, err := realIn(dir, self, func(d string) (string, bool) { return filepath.Join(d, Name()), true }); !errors.Is(err, ErrNoGH) {
		t.Errorf("a PATH with only the shim = %q, %v, want ErrNoGH", got, err)
	}
	if err := linkWith(dir, next, refused); err != nil {
		t.Fatalf("a skein since replaced: %v", err)
	}
	if !sameFile(at, next) || sameFile(at, self) {
		t.Error("the shim still leads to the skein that was replaced")
	}
	other := filepath.Join(root, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	stranger := filepath.Join(other, Name())
	if err := os.WriteFile(stranger, []byte("a person's gh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := linkWith(other, self, refused); err == nil {
		t.Error("a gh that is not skein's was replaced")
	}
	if b, err := os.ReadFile(stranger); err != nil || string(b) != "a person's gh" {
		t.Errorf("the gh that is not skein's reads %q, %v", b, err)
	}
	// a person's own gh put where skein's shim was, its marker still beside it
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte("a person's gh"), 0o700); err != nil {
		t.Fatal(err)
	}
	for how, link := range map[string]func(string, string) error{"no link may be made": refused, "a link may be made": os.Symlink} {
		if err := linkWith(dir, next, link); err == nil {
			t.Errorf("%s: a person's gh was replaced for the marker beside it", how)
		}
		if b, err := os.ReadFile(at); err != nil || string(b) != "a person's gh" {
			t.Errorf("%s: the person's gh reads %q, %v", how, b, err)
		}
	}
	if err := linkWith(filepath.Join(root, "none"), filepath.Join(root, "no-such-skein"), refused); err == nil {
		t.Error("a shim was made of a binary that is not there")
	}
}
