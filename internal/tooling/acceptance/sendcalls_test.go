package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// Through the binary with a fake gh that counts its calls: a send to
// an on-demand builder holding ten notes, each about a ticket of its own,
// reads every ticket in one call, and a second send within five minutes, a
// process of its own, reads none, from the answer the first left in skein's
// state folder.
//
// What it costs when this fails: every skein agent send spends a GitHub call a
// held note, made in turn, and two fleets sending run the account's shared
// API budget to 0 (4 Dec, 03:11Z).
func TestASendReadsItsHeldNotesTicketsInOneCall(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil || onDemand == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	gh := standin.Place(t, t.TempDir(), "gh")
	issue, calls := filepath.Join(t.TempDir(), "issue.json"), filepath.Join(t.TempDir(), "gh-calls")
	env["SKEIN_GH"], env["SKEIN_FAKE_GH_STATE"], env["SKEIN_FAKE_GH_CALLS"] = gh, issue, calls
	if err := os.WriteFile(issue, []byte(`{"state":"open","milestone":{"title":"v1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	for i := range 10 {
		enginetest.Hold(t, env, "tidy", "builder-1", spec.HeldNote{ID: fmt.Sprintf("send-bbbb%04d", i), At: at, From: "hub",
			Text: fmt.Sprintf("%d is yours", 70+i), Ticket: fmt.Sprintf("me/tidy#%d", 70+i), Seen: "open|v1"})
	}
	count := func() int {
		b, _ := os.ReadFile(calls) // no call yet is 0
		return strings.Count(string(b), "\n")
	}
	r := run("agent", "send", "builder-1", "one more", "--dry-run")
	if r.Code != 0 && r.Code != ending.Code(ending.Refused) || strings.Contains(r.Out(), "would drop") {
		t.Fatalf("send: exit %d:\n%s", r.Code, r.Out())
	}
	if n := count(); n != 1 {
		b, _ := os.ReadFile(calls) // for the message
		t.Fatalf("a send to a builder-1 holding 10 notes made %d gh calls, want 1:\n%s", n, b)
	}
	run("agent", "send", "builder-1", "and another", "--dry-run")
	if n := count(); n != 1 {
		t.Errorf("a second send within 5 minutes made %d more gh calls, want 0", n-1)
	}
}

// sendAsks is the most a posted send may ask of the Engine, whatever the
// fleet's size: the roster's three reads, the Engine's "are you up", the
// note's post and its line, the fleets and which are kept, the agents' rows,
// the bindings, the nudge, the stops, the ledger for what holds the start,
// and the line for a note left held. The send of the events the command
// recorded is not one of them: the time batches it.
const sendAsks = 14

// Through the binary, over a roster of 31 agents with the Engine's worker
// keeping its world: a send that posts plans nothing, since a round wakes the
// agent, so it asks the Engine sendAsks times in all, for the ledger once at
// most, and runs neither the launcher nor the runtime. No start fits the
// disk's floor, so the agent stays down and the send says what it waits on.
//
// What it costs when this fails: every note an agent sends reads the whole
// fleet live, about fifty asks over this roster, one an agent among them,
// and a busy fleet's sends hold the Engine.
func TestAPostedSendAsksTheEngineAFewTimesInAll(t *testing.T) {
	t.Parallel()
	run, env, _ := keptFleet(t)
	if err := os.WriteFile(filepath.Join(env[clitest.VarConfig], "skein", "machine.toml"), []byte("disk.available = \"900000G\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	posted(t, run("agent", "send", "builder-1", "the first"))
	const kept = "as the Engine read it"
	each := time.NewTicker(200 * time.Millisecond)
	defer each.Stop()
	for end := time.Now().Add(30 * time.Second); ; <-each.C {
		// the worker's round has queued the start, its one line, and kept a world since
		if strings.Contains(enginetest.Ledger(t, env, "tidy"), `"action":"queued"`) {
			if r := run("agent", "send", "builder-1", "the second", "--dry-run"); strings.Contains(r.Out(), kept) {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatalf("the worker kept no world past the queued start within 30s:\n%s", enginetest.Ledger(t, env, "tidy"))
		}
	}
	if n := strings.Count(enginetest.Ledger(t, env, "tidy"), `"action":"note left held"`); n != 1 {
		t.Errorf("one posted send and dry runs after it left %d lines of a note left held, want the posted one's", n)
	}
	env["SKEIN_STATUS_TRACE"] = "1"
	r := run("agent", "send", "builder-1", "the second")
	posted(t, r)
	if r.Code != 0 || !strings.Contains(r.Out(), "waits in builder-1's inbox; builder-1 is queued: ") {
		t.Errorf("a send to an agent with no room: exit %d, want it posted with what it waits on:\n%s", r.Code, r.Out())
	}
	var asks, ledgers int
	for l := range strings.Lines(r.Stderr) {
		switch what, _ := strings.CutPrefix(l, "trace "); {
		case strings.HasPrefix(what, "engine POST "+spec.EngineMachineEventsPath+" "):
		case strings.HasPrefix(what, "engine GET "+spec.EngineLedgerPath+" "):
			ledgers++
			asks++
		case strings.HasPrefix(what, "engine "):
			asks++
		case strings.HasPrefix(what, "tmux "), strings.HasPrefix(what, "claude "):
			t.Errorf("a posted send ran %s", strings.TrimSpace(what))
		}
	}
	if ledgers > 1 || asks > sendAsks || asks == 0 {
		t.Errorf("a posted send asked the Engine %d times, for the ledger %d, want at most %d and once at most:\n%s", asks, ledgers, sendAsks, r.Stderr)
	}
}
