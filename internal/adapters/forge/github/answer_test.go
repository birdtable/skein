package github

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// routed is a gh that answers from routes, and what it was asked, a call a
// line, each time it is read.
func routed(t *testing.T, routes map[string]ghAnswer) (asked func() []string) {
	t.Helper()
	dir := isolate.TempDir(t)
	b, err := json.Marshal(routes)
	if err != nil {
		t.Fatal(err)
	}
	table, calls := filepath.Join(dir, "routes.json"), filepath.Join(dir, "calls")
	if err := os.WriteFile(table, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_GH", standin.Place(t, dir, "gh"))
	t.Setenv("SKEIN_FAKE_GH_ROUTES", table)
	t.Setenv("SKEIN_FAKE_GH_CALLS", calls)
	return func() []string {
		b, err := os.ReadFile(calls)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

// A caller that counts its calls (forgelimit.Asking) is asked before each one
// starts, and a call it refuses never leaves the machine; its error is the
// refusal, still one that passes where that is.
//
// What it costs when this fails: the run log's share of the hour is counted
// after it is spent, or not at all.
func TestACallItsCallerRefusesIsNotStarted(t *testing.T) { //nolint:paralleltest // serial: routed sets SKEIN_GH
	asked := routed(t, map[string]ghAnswer{"api repos/acme/hq": {Out: `{"default_branch":"main"}`}})
	room := 1
	ctx := forgelimit.Asking(t.Context(), func(context.Context) error {
		if room == 0 {
			return spec.ErrRunLogTransient
		}
		room--
		return nil
	})
	if _, err := New(isolate.TempDir(t)).RunLog(ctx, "acme/hq", testDayLog, ""); !errors.Is(err, spec.ErrRunLogTransient) {
		t.Errorf("the refused call's error is %v, want the refusal", err)
	}
	if got := asked(); len(got) != 1 || room != 0 {
		t.Errorf("gh was asked %d times, want the one call there was room for:\n%s", len(got), strings.Join(got, "\n"))
	}
}

// Once GitHub says that the login's calls are used up, no call is started
// before the reset it names, by this Reader or another over the same state
// folder; the error says until when, and is one that passes, so a run log's
// line is kept. GraphQL is counted apart and is still asked.
//
// What it costs when this fails: every agent on the login is refused while
// skein goes on asking each minute, and GitHub may lock the login out for
// longer.
func TestNoCallIsMadeBeforeTheResetGitHubNames(t *testing.T) { //nolint:paralleltest // serial: routed sets SKEIN_GH
	now := time.Now()
	head := "HTTP/2.0 403 Forbidden\r\nDate: " + now.Add(-3*time.Hour).UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT") + // a clock three hours off this one's
		"\r\nX-Ratelimit-Remaining: 0\r\nX-Ratelimit-Reset: " + strconv.FormatInt(now.Add(-3*time.Hour+20*time.Minute).Unix(), 10)
	asked := routed(t, map[string]ghAnswer{
		"api repos/acme/hq": {Head: head, Out: `{"message":"API rate limit exceeded"}`, Err: "gh: API rate limit exceeded for user ID 1 (HTTP 403)", Code: 1},
	})
	state := isolate.TempDir(t)
	for i, r := range []Reader{New(state), New(state), {StateDir: state}} {
		_, err := r.RunLog(t.Context(), "acme/hq", testDayLog, "")
		after := time.Now()
		var used *forgelimit.UsedUp
		if !errors.As(err, &used) || !errors.Is(err, spec.ErrRunLogTransient) {
			t.Fatalf("read %d: %v, want the limit, as a failure that passes", i, err)
		}
		// The reset is 20 minutes after the first answer, in whole seconds, and
		// the later reads keep it, so the earliest it can be is counted from now.
		if used.Until.Before(now.Add(20*time.Minute-time.Second)) || used.Until.After(after.Add(20*time.Minute+time.Second)) {
			t.Errorf("read %d waits until %s, want 20 minutes after the answer, asked between %s and %s", i, used.Until, now, after)
		}
	}
	if got := asked(); len(got) != 1 {
		t.Errorf("gh was asked %d times, want once:\n%s", len(got), strings.Join(got, "\n"))
	}
	if _, held := forgelimit.Until(state, forgelimit.GraphQL, now); held {
		t.Error("GraphQL is held by the plain calls' limit")
	}
}

// What an answer says of the limit: none remaining, on a good answer too,
// waits for the reset; a named wait is taken; a refusal for the limit that
// names nothing waits a minute; any other refusal is no limit.
//
// What it costs when this fails: a refusal that has nothing to do with the
// limit stops every call for an hour, or a real one does not.
func TestWhatAnAnswerSaysOfTheLimit(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	reset := "\r\nX-Ratelimit-Reset: " + strconv.FormatInt(now.Add(time.Minute*7).Unix(), 10)
	for _, c := range []struct {
		name, head, stderr string
		want               time.Duration
	}{
		{"calls remain", "HTTP/2.0 200 OK\r\nX-Ratelimit-Remaining: 12" + reset, "", 0},
		{"the last call", "HTTP/2.0 200 OK\r\nX-Ratelimit-Remaining: 0" + reset, "", 7 * time.Minute},
		{"a named wait", "HTTP/2.0 429 Too Many Requests\r\nRetry-After: 90\r\nX-Ratelimit-Remaining: 40" + reset, "", 90 * time.Second},
		{"a limit with no time", "HTTP/2.0 403 Forbidden\r\nX-Ratelimit-Remaining: 40" + reset, "gh: You have exceeded a secondary rate limit (HTTP 403)", time.Minute},
		{"a permission", "HTTP/2.0 403 Forbidden\r\nX-Ratelimit-Remaining: 40" + reset, "gh: Resource not accessible by integration (HTTP 403)", 0},
		{"no headers", "", "", 0},
	} {
		out := "body\r\nand more\n"
		a := answered([]byte(c.head + "\r\n\r\n" + out))
		if c.head == "" {
			a = answered([]byte(out))
		}
		if string(a.body) != out {
			t.Errorf("%s: body %q, want it as it was sent", c.name, a.body)
		}
		until, used := a.usedUp(now, c.stderr)
		if used != (c.want > 0) || used && until.Sub(now) != c.want {
			t.Errorf("%s: used up %v, until %s from now; want %s", c.name, used, until.Sub(now), c.want)
		}
	}
}

// A Reader that lives on asks only for what no earlier read answered: a team
// with no folder costs no call, a second write reads the head by its
// version, GitHub's "not modified" is the head it had, and the log's text
// and tree are not read again.
//
// What it costs when this fails: each write of the run log is 15 calls and
// more, and one fleet uses up what every agent on the login shares.
func TestAWritesReadsAreAskedOnce(t *testing.T) { //nolint:paralleltest // serial: routed sets SKEIN_GH
	const (
		ref  = "api repos/acme/hq/git/ref/heads/trunk"
		etag = `W/"v1"`
	)
	headAt := `{"object":{"sha":"` + headSHA + `"}}`
	asked := routed(t, map[string]ghAnswer{
		"api repos/acme/hq":                {Out: `{"default_branch":"trunk"}`},
		ref:                                {Head: "HTTP/2.0 200 OK\r\nEtag: " + etag, Out: headAt},
		ref + " -H If-None-Match: " + etag: {Head: "HTTP/2.0 304 Not Modified\r\nEtag: " + etag, Err: "gh: HTTP 304", Code: 1},
		runsFolder:                         {Out: listed("file", 17)},
		rawBlob:                            {Out: "NOW (hub): first"},
		"api repos/acme/hq/git/commits/" + headSHA:                  {Out: `{"tree":{"sha":"` + treeSHA + `"}}`},
		"api -X POST repos/acme/hq/git/blobs --input -":             {Out: `{"sha":"` + newTreeSHA + `"}`},
		"api -X POST repos/acme/hq/git/trees --input -":             {Out: `{"sha":"` + newTreeSHA + `"}`},
		"api -X POST repos/acme/hq/git/commits --input -":           {Out: `{"sha":"` + madeSHA + `"}`},
		"api -X PATCH repos/acme/hq/git/refs/heads/trunk --input -": {Out: `{"object":{"sha":"` + madeSHA + `"}}`},
		strings.Replace(runsFolder, headSHA, madeSHA, 1):            {Out: strings.Replace(listed("file", 30), blobSHA, newTreeSHA, 1)},
	})
	r := New(isolate.TempDir(t))
	read := func(file, commit, want string) spec.RunLogFile {
		t.Helper()
		got, err := r.RunLog(t.Context(), "acme/hq", file, commit)
		if err != nil || got.Text != want {
			t.Fatalf("%s at %q read %q, %v; want %q", file, commit, got.Text, err, want)
		}
		return got
	}
	at := read(testDayLog, "", "NOW (hub): first\n")
	for _, team := range []string{"shop", "ops", "web"} {
		read("docs/runs/"+team+"/"+testDay, at.Commit, "")
	}
	text := at.Text + "NOW (hub): two\n"
	commit, err := r.PutRunLog(t.Context(), spec.RunLogPut{Repo: "acme/hq", Runs: "docs/runs", File: testDayLog, Text: text, Parent: at.Commit, Message: "runs: hub"})
	if err != nil {
		t.Fatal(err)
	}
	read(testDayLog, commit, text)
	if got := asked(); len(got) != 10 {
		t.Errorf("the first write asked %d times, want 10:\n%s", len(got), strings.Join(got, "\n"))
	}
	before := len(asked())
	read(testDayLog, "", "NOW (hub): first\n") // the ref says it has not moved
	if got := asked()[before:]; len(got) != 1 || !strings.Contains(got[0], "If-None-Match") {
		t.Errorf("the next read asked:\n%s\nwant the head alone, by its version", strings.Join(got, "\n"))
	}
}

// A folder too long for one list is not taken for whole: a day it leaves out
// is asked for by its own name.
//
// What it costs when this fails: after three years of logs the newest day
// reads as not there, and each write starts it over, losing its lines.
func TestADayPastWhatAFoldersListHoldsIsRead(t *testing.T) { //nolint:paralleltest // serial: routed sets SKEIN_GH
	long := make([]fileEntry, folderMost)
	for i := range long {
		long[i] = fileEntry{Name: "2020-" + strconv.Itoa(i), Type: "file"}
	}
	b, err := json.Marshal(long)
	if err != nil {
		t.Fatal(err)
	}
	routed(t, map[string]ghAnswer{
		runsFolder: {Out: string(b)},
		"api repos/acme/hq/contents/" + testDayLog + "?ref=" + headSHA + " --jq " + fileShape: {Out: `{"type":"file","sha":"` + blobSHA + `","size":17}`},
		rawBlob: {Out: "NOW (hub): first"},
	})
	got, err := New("").RunLog(t.Context(), "acme/hq", testDayLog, headSHA)
	if err != nil || got.Text != "NOW (hub): first\n" {
		t.Errorf("read %q, %v; want the day's log", got.Text, err)
	}
}

// A repo whose default branch was renamed is asked for its new name.
//
// What it costs when this fails: no NOW line lands for an hour after the
// rename.
func TestARenamedDefaultBranchIsAskedForAgain(t *testing.T) { //nolint:paralleltest // serial: routed sets SKEIN_GH
	routed(t, map[string]ghAnswer{
		"api repos/acme/hq":                     {Out: `{"default_branch":"trunk"}`},
		"api repos/acme/hq/git/ref/heads/old":   {Err: "gh: Not Found (HTTP 404)", Code: 1},
		"api repos/acme/hq/git/ref/heads/trunk": {Out: `{"object":{"sha":"` + headSHA + `"}}`},
	})
	r := New("")
	r.kept.with("acme/hq", func(k *repoKept) { k.branch, k.branchAt = "old", time.Now() })
	if got, err := r.head(t.Context(), "acme/hq"); err != nil || got != headSHA {
		t.Errorf("the head is %q, %v; want %s", got, err, headSHA)
	}
}
