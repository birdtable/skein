package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// #4013. Through the binary with a fake gh that counts its calls: a send to
// an on-demand builder holding ten notes, each about a ticket of its own,
// reads every ticket in one call, and a second send within five minutes, a
// process of its own, reads none, from the answer the first left in skein's
// state folder.
//
// What it costs when this fails: every skein send spends a GitHub call a
// held note, made in turn, and two fleets sending run the account's shared
// API budget to 0 (4 Dec, 03:11Z).
func TestASendReadsItsHeldNotesTicketsInOneCall(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil || onDemand == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	gh := standin.Place(t, t.TempDir(), "gh")
	issue, calls := filepath.Join(t.TempDir(), "issue.json"), filepath.Join(t.TempDir(), "gh-calls")
	env["SKEIN_GH"], env["SKEIN_FAKE_GH_STATE"], env["SKEIN_FAKE_GH_CALLS"] = gh, issue, calls
	if err := os.WriteFile(issue, []byte(`{"state":"open","milestone":{"title":"v1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	inbox := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder", "inbox.jsonl")
	if err := os.MkdirAll(filepath.Dir(inbox), 0o700); err != nil {
		t.Fatal(err)
	}
	var notes strings.Builder
	at := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	for i := range 10 {
		fmt.Fprintf(&notes, `{"id":"send-bbbb%04d","at":%q,"from":"hub","text":"%d is yours","ticket":"me/tidy#%d","seen":"open|v1"}`+"\n", i, at, 70+i, 70+i)
	}
	if err := os.WriteFile(inbox, []byte(notes.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		b, _ := os.ReadFile(calls) // no call yet is 0
		return strings.Count(string(b), "\n")
	}
	r := run("send", "builder", "one more")
	if r.Code != 0 && r.Code != ending.Code(ending.Refused) || strings.Contains(r.Out(), "would drop") {
		t.Fatalf("send: exit %d:\n%s", r.Code, r.Out())
	}
	if n := count(); n != 1 {
		b, _ := os.ReadFile(calls) // for the message
		t.Fatalf("a send to a builder holding 10 notes made %d gh calls, want 1:\n%s", n, b)
	}
	run("send", "builder", "and another")
	if n := count(); n != 1 {
		t.Errorf("a second send within 5 minutes made %d more gh calls, want 0", n-1)
	}
}
