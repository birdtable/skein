package shim

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust/trusttest"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// ghAnswer is what the stand-in gh prints for one call.
type ghAnswer struct {
	Head string `json:"head,omitempty"`
	Out  string `json:"out,omitempty"`
	Err  string `json:"err,omitempty"`
	Code int    `json:"code,omitempty"`
}

// asGitHub has the stand-in gh answer by a table the test writes again, and
// returns that and the calls gh was asked since the last look.
func asGitHub(t *testing.T) (answers func(map[string]ghAnswer), asked func() []string) {
	t.Helper()
	dir := isolate.TempDir(t)
	table, calls := filepath.Join(dir, "routes.json"), filepath.Join(dir, "calls")
	t.Setenv("SKEIN_GH", standin.Place(t, dir, "gh"))
	t.Setenv("SKEIN_FAKE_GH_ROUTES", table)
	t.Setenv("SKEIN_FAKE_GH_CALLS", calls)
	return func(m map[string]ghAnswer) {
			t.Helper()
			b, err := json.Marshal(m)
			if err == nil {
				err = os.WriteFile(table, b, 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}, func() []string {
			t.Helper()
			b, err := os.ReadFile(calls)
			if err == nil {
				err = os.Remove(calls)
			}
			if err != nil {
				t.Fatal(err)
			}
			return strings.Split(strings.TrimSpace(string(b)), "\n")
		}
}

// ran is c's run of args: its exit status and what it printed on stdout.
func ran(t *testing.T, c CLI, args ...string) (int, string) {
	t.Helper()
	out, err := os.Create(filepath.Join(isolate.TempDir(t), "out"))
	if err != nil {
		t.Fatal(err)
	}
	said, err := os.Create(filepath.Join(isolate.TempDir(t), "err"))
	if err != nil {
		t.Fatal(err)
	}
	defer said.Close()
	c.out, c.errOut = out, said
	code, err := c.Run(t.Context(), args)
	if err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(out)
	if cerr := out.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	return code, strings.TrimSpace(string(b))
}

// A read asked again carries the version of the answer kept, and where GitHub
// says that it still holds, the agent is given that answer; a changed one is
// GitHub's new answer, and kept in its place. A 304 of a version other than
// the kept one is never answered with it: the read is asked again in full.
//
// What it costs when this fails: a poll of a run that stands still spends the
// calls every agent of the login shares; or an agent reads a run as pending
// that has ended.
func TestARepeatedReadIsAskedByItsVersion(t *testing.T) { //nolint:paralleltest // serial: asGitHub sets the environment
	answers, asked := asGitHub(t)
	c := CLI{Kept: filepath.Join(isolate.TempDir(t), "kept")}
	const read, one, two = "api repos/acme/app/actions/runs/1", `W/"one"`, `W/"two"`
	ok := func(etag, out string) ghAnswer {
		return ghAnswer{Head: "HTTP/2.0 200 OK\r\nEtag: " + etag, Out: out}
	}
	same := func(etag string) ghAnswer {
		return ghAnswer{Head: "HTTP/2.0 304 Not Modified\r\nEtag: " + etag, Err: "gh: HTTP 304", Code: 1}
	}
	if1, if2 := read+" -H If-None-Match: "+one, read+" -H If-None-Match: "+two
	for _, s := range []struct {
		name  string
		gh    map[string]ghAnswer
		want  string
		calls []string
	}{
		{"the first", map[string]ghAnswer{read: ok(one, "pending")}, "pending", []string{read}},
		{"unchanged", map[string]ghAnswer{if1: same(one)}, "pending", []string{if1}},
		{"unchanged, by a strong version", map[string]ghAnswer{if1: same(`"one"`)}, "pending", []string{if1}},
		{"changed", map[string]ghAnswer{if1: ok(two, "green")}, "green", []string{if1}},
		{"another's 304", map[string]ghAnswer{if2: same(one), read: ok(two, "red")}, "red", []string{if2, read}},
	} {
		answers(s.gh)
		code, got := ran(t, c, strings.Fields(read)...)
		if calls := asked(); code != 0 || got != s.want || !slices.Equal(calls, s.calls) {
			t.Errorf("%s: exit %d, %q, asked %q; want %q, asked %q", s.name, code, got, calls, s.want, s.calls)
		}
	}
	answers(map[string]ghAnswer{if2: {Head: "HTTP/2.0 404 Not Found", Out: "gone", Err: "gh: Not Found (HTTP 404)", Code: 1}})
	if code, got := ran(t, c, strings.Fields(read)...); code != 1 || got != "gone" {
		t.Errorf("a read GitHub refuses: exit %d, %q; want 1 and its own words, no header", code, got)
	}
}

// Only a read whose print is the answer's alone is asked by version.
//
// What it costs when this fails: a write is sent with a condition, or an
// agent is given what a filter printed at another hour or in another folder.
func TestWhatIsAskedByItsVersion(t *testing.T) {
	t.Parallel()
	c := CLI{Kept: "kept"}
	for args, want := range map[string]bool{
		"api repos/acme/app":                       true,
		"api --cache 1m0s repos/acme/app -q .name": true,
		"api -X GET repos/acme/app --jq=.name":     true,
		"api -X POST repos/acme/app/issues":        false,
		"api repos/acme/app/issues -f title=x":     false,
		"api graphql":                              false,
		"api repos/{owner}/{repo}":                 false,
		"api repos/:owner/:repo":                   false,
		"api --paginate repos/acme/app/issues":     false,
		"api -i repos/acme/app":                    false,
		"api -H If-None-Match:x repos/acme/app":    false,
		"api repos/acme/app -t {{timeago}}":        false,
		"api repos/acme/app -q now":                false,
		"api repos/acme/app -q":                    false,
		"run view 1":                               false,
	} {
		if got := c.byVersion(strings.Fields(args)); got != want {
			t.Errorf("gh %s: by version %v, want %v", args, got, want)
		}
	}
	if (CLI{}).byVersion([]string{"api", "repos/acme/app"}) {
		t.Error("with nowhere to keep an answer a read is asked by version")
	}
}

// gh lays an answer out for a terminal, so a read printed to one is gh's own
// to print: where the caller says the output is one, or the environment does.
//
// What it costs when this fails: a person at an agent's terminal reads the
// answer with no colour, or a colour asked for is lost.
func TestAReadToATerminalIsGhsToPrint(t *testing.T) {
	t.Setenv("GH_FORCE_TTY", "")
	t.Setenv("CLICOLOR_FORCE", "")
	at := func(is bool) CLI { return CLI{Terminal: func() bool { return is }} }
	if (CLI{}).toATerminal() || at(false).toATerminal() || !at(true).toATerminal() {
		t.Error("a read is laid out for a terminal by something else than its caller's word")
	}
	t.Setenv("CLICOLOR_FORCE", "1")
	if !at(false).toATerminal() {
		t.Error("a forced colour is not gh's to print")
	}
}

// The reads kept are keptReads at most, and gh's own cache is no part of
// what a read is kept by.
//
// What it costs when this fails: the agent's folder grows with every page it
// reads, or a changed [forge] cache forgets every version.
func TestTheKeptReadsAreBounded(t *testing.T) {
	t.Parallel()
	c := CLI{Kept: isolate.TempDir(t)}
	for i := range keptReads + 5 {
		keep(c.keptFile([]string{"api", strings.Repeat("x", i+1)}), keptRead{ETag: "e"})
	}
	if all, err := os.ReadDir(c.Kept); err != nil || len(all) != keptReads {
		t.Errorf("%d reads kept, %v; want %d", len(all), err, keptReads)
	}
	if a, b := c.keptFile([]string{"api", "--cache", "1m0s", "x"}), c.keptFile([]string{"api", "x"}); a != b {
		t.Errorf("a cached read is kept as %s, and as %s without", a, b)
	}
}

// A read is kept for keptFor from when GitHub gave it, however often it is
// asked again since, and any later call of gh lets it go. The folder and the
// file are this account's alone.
//
// What it costs when this fails: what a private repo answered lies on the
// disk for as long as the agent has a folder, or another account reads it.
func TestAKeptReadIsLetGoByItsAge(t *testing.T) { //nolint:paralleltest // serial: asGitHub sets the environment
	answers, asked := asGitHub(t)
	c := CLI{Kept: filepath.Join(isolate.TempDir(t), "kept")}
	const read, etag = "api repos/acme/app", `W/"one"`
	args := strings.Fields(read)
	again := read + " -H If-None-Match: " + etag
	answers(map[string]ghAnswer{
		read:      {Head: "HTTP/2.0 200 OK\r\nEtag: " + etag, Out: "app"},
		again:     {Head: "HTTP/2.0 304 Not Modified\r\nEtag: " + etag, Err: "gh: HTTP 304", Code: 1},
		"pr list": {},
	})
	kept := func(age time.Duration) {
		t.Helper()
		at := time.Now().Add(-age)
		if err := os.Chtimes(c.keptFile(args), at, at); err != nil {
			t.Fatal(err)
		}
	}
	ran(t, c, args...)
	trusttest.Perm(t, c.Kept, 0o700)
	trusttest.Perm(t, c.keptFile(args), 0o600)
	kept(keptFor - time.Hour)
	before, err := os.Stat(c.keptFile(args))
	if err != nil {
		t.Fatal(err)
	}
	ran(t, c, args...)
	if calls := asked(); !slices.Equal(calls, []string{read, again}) {
		t.Errorf("a read kept for less than %s: asked %q, want by its version", keptFor, calls)
	}
	if after, err := os.Stat(c.keptFile(args)); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("a read asked again is kept anew from then: %v, %v", after, err)
	}
	kept(keptFor + time.Hour)
	if _, got := ran(t, c, args...); got != "app" {
		t.Errorf("a read let go prints %q", got)
	}
	if calls := asked(); !slices.Equal(calls, []string{read}) {
		t.Errorf("a read kept for more than %s: asked %q, want in full", keptFor, calls)
	}
	kept(keptFor + time.Hour)
	if _, err := c.Run(t.Context(), []string{"pr", "list"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(c.keptFile(args)); !os.IsNotExist(err) {
		t.Errorf("a read kept for more than %s is there after another call of gh: %v", keptFor, err)
	}
}
