package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein job stop refuses a session id as its argument, with a
// one-line reason, from an agent's session and from a terminal alike, and
// writes nothing to the state folder, no ledger line among it: a job is a
// command in its own process tree, not a session, and nothing is looked
// up for one.
//
// What it costs when this fails: a stop meant for a session reads as a
// job's, or a session id is looked up and a session is touched.
func TestJobStopRefusesASessionID(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	for _, agent := range []string{"builder-2", ""} {
		t.Setenv("SKEIN_PROJECT", "acme")
		t.Setenv("SKEIN_AGENT", agent)
		out, code := capture(t, func() int { return JobStop(envDirs(t), "0f1e2d3c-4b5a-4968-8776-655443322110", true) })
		if code != ending.Code(ending.Usage) || !strings.Contains(out, "0f1e2d3c-4b5a-4968-8776-655443322110: a job is not a session") || strings.Count(strings.TrimSpace(out), "\n") > 1 {
			t.Errorf("agent %q: exit %d:\n%s", agent, code, out)
		}
	}
	if es, err := os.ReadDir(state); err != nil || len(es) != 0 {
		t.Errorf("the state folder was written: %v %v", es, err)
	}
}

// fakeToken is a made-up secret of no entropy, so no scanner takes it for a
// real one; redact's generic-api-key rule takes out a TOKEN= set to it.
const fakeToken = "x7x7x7x7x7x7x7x7"

// a job started with a token inline holds its command with the
// token masked, so the slot file every agent can read keeps none, and says
// how many it masked; a holder an older binary wrote raw lists masked, in
// skein job's text and its --json alike.
//
// What it costs when this fails: one agent's inline GITHUB_TOKEN is read
// by every agent on the machine, from skein job or the slot file.
func TestAJobCommandIsMasked(t *testing.T) {
	t.Parallel()
	argv := []string{"GITHUB_TOKEN=" + fakeToken, "NODE_AUTH_TOKEN=" + fakeToken, "make", "release"}
	// the command a slot holds
	got, n := jobs.MaskedCommand(argv)
	if strings.Contains(got, fakeToken) || n != 2 || !strings.HasSuffix(got, " make release") {
		t.Errorf("the held command = %q, %d masked; want both tokens masked, 2, and the command kept", got, n)
	}
	if plain, n := jobs.MaskedCommand([]string{"go", "test", "./..."}); plain != "go test ./..." || n != 0 {
		t.Errorf("a command with no secret = %q, %d masked", plain, n)
	}
	if note := jobs.MaskedNote(2); !strings.HasPrefix(note, "2 secrets masked") {
		t.Errorf("the count reads %q", note)
	}
	// a holder and a waiter from an older, raw slot file, as text and --json list them
	raw := jobs.Holder{Job: "heavy-test", Project: "acme", Agent: "builder-2", Command: strings.Join(argv, " ")}
	qs := []jobs.Queue{{Name: "heavy-test", Rule: roster.Job{Slots: 1},
		Status: jobs.Status{Holders: []jobs.Holder{raw}, Waiting: []jobs.Holder{raw}}}}
	if n := jobs.MaskQueues(qs); n != 4 {
		t.Errorf("the listing masked %d secrets, want 4", n)
	}
	// --json prints jobs.Listing's shape as it is
	for _, listed := range []string{qs[0].Status.Holders[0].Command, qs[0].Status.Waiting[0].Command, fmt.Sprintf("%+v", jobs.Listing(qs))} {
		if strings.Contains(listed, fakeToken) || !strings.Contains(listed, "make release") {
			t.Errorf("an older holder lists a raw token or no command: %s", listed)
		}
	}
}

// from any project on the machine, skein job names the holder of a
// slot by project/agent with the lead that roster names and the roster
// file, in its text and in --json: here shop's builder-a, whose lead is
// shop/lead-b.
//
// What it costs when this fails: a waiter reads shop/builder-a alone, takes
// shop for its own project's team, and asks the wrong lead to yield.
func TestJobNamesAHoldersLeadAndRoster(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("XDG_CONFIG_HOME", isolate.TempDir(t))
	t.Setenv("XDG_DATA_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	d := envDirs(t)
	shop := filepath.Join(isolate.TempDir(t), "skein.toml") // past its links, as registry.Register holds it
	if err := os.WriteFile(shop, []byte("project = \"shop\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\n"+
		"lead-b = { kind = \"lead\", repo = \"me/shop\" }\nbuilder-a = { kind = \"builder\", reports_to = \"lead-b\", repo = \"me/shop\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(d, "shop", shop, time.Now()); err != nil {
		t.Fatal(err)
	}
	all := map[string]roster.Job{"heavy-test": {Slots: 1}}
	dir, err := jobs.DirOf(d, "heavy-test", all["heavy-test"])
	if err != nil {
		t.Fatal(err)
	}
	h, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: 1, Holder: jobs.Holder{Job: "heavy-test", Project: "shop", Agent: "builder-a", PID: os.Getpid(), Command: "go test ./..."}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Release() }()
	out, code := capture(t, func() int { return jobList(d, all, false) })
	if code != 0 || !strings.Contains(out, "shop/builder-a") || !strings.Contains(out, "lead shop/lead-b, in "+shop+"; since ") {
		t.Errorf("skein job: exit %d\n%s", code, out)
	}
	out, code = capture(t, func() int { return jobList(d, all, true) })
	if code != 0 || !strings.Contains(out, `"lead": "shop/lead-b"`) || !strings.Contains(out, `"roster": `+js(shop)) {
		t.Errorf("skein job --json: exit %d\n%s", code, out)
	}
}
