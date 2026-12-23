package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// Through the binary against the fake tmux and a fake gh: a note held
// for an on-demand builder is dropped, unread and logged, when its ticket
// has closed, moved milestone (each since the note was sent, and the note
// older than a kept state of its ticket), or the note outlived the roster's
// held_note_ttl, or when its sender takes it back, and none of them wakes
// the builder. A note whose ticket still stands does (the control).
//
// What it costs when this fails: a lead's deferred or withdrawn work is
// delivered hours later as a dispatch, and a builder spends a start on it.
func TestAHeldNoteIsDroppedWhenItsTicketMovesOnOrItExpiresOrItIsWithdrawn(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil || onDemand == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	gh := standin.Place(t, t.TempDir(), "gh")
	issue := filepath.Join(t.TempDir(), "issue.json")
	env["SKEIN_GH"], env["SKEIN_FAKE_GH_STATE"] = gh, issue
	setIssue := func(state, milestone string) {
		t.Helper()
		body := fmt.Sprintf(`{"state":%q,"milestone":{"title":%q}}`, state, milestone)
		if err := os.WriteFile(issue, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hold := func(id, from, text, ticket, seen string, age time.Duration) {
		t.Helper()
		at := time.Now().Add(-age).UTC().Truncate(time.Second)
		enginetest.Hold(t, env, "tidy", "builder", spec.HeldNote{ID: id, At: at, From: from, Text: text, Ticket: ticket, Seen: seen})
	}
	starts := func() int { return strings.Count(calls(t, env), "new-session -d -s tidy_builder") }
	dropped := func(r string, id string) {
		t.Helper()
		if !strings.Contains(r, "dropped the note "+id) || !strings.Contains(r, "nothing is held for builder") {
			t.Errorf("release did not drop %s:\n%s", id, r)
		}
		if starts() != 0 {
			t.Errorf("a dropped note woke the builder:\n%s", calls(t, env))
		}
	}

	// closed: the ticket is gone by the time the note would be delivered
	setIssue("open", "v1")
	hold("send-aaaa0001", "hub", "62 is yours", "me/tidy#62", "open|v1", 10*time.Minute)
	setIssue("closed", "v1")
	r := run("agent", "send", "--held", "builder", "--dry-run")
	if r.Code != 0 || !strings.Contains(r.Out(), "send-aaaa0001") || !strings.Contains(r.Out(), "1 note held for builder") || starts() != 0 {
		t.Fatalf("a dry release, which lists the note: exit %d:\n%s", r.Code, r.Out())
	}
	r = run("agent", "send", "--held", "builder", "--apply")
	dropped(r.Out(), "send-aaaa0001")
	if led := enginetest.Ledger(t, env, "tidy"); !strings.Contains(led, `"action":"dropped"`) ||
		!strings.Contains(led, "me/tidy#62") || strings.Contains(led, "62 is yours") {
		t.Errorf("the ledger holds no dropped line for the ticket, or holds the text:\n%s", led)
	}

	// deferred by a move to another milestone, as 28 Oct's was by a comment
	setIssue("open", "v1")
	hold("send-aaaa0002", "hub", "63 is yours", "me/tidy#63", "open|v1", 10*time.Minute)
	setIssue("open", "Later")
	dropped(run("agent", "send", "--held", "builder", "--apply").Out(), "send-aaaa0002")

	// held past held_note_ttl, 12h by default
	hold("send-aaaa0003", "hub", "no ticket, a day old", "", "", 13*time.Hour)
	dropped(run("agent", "send", "--held", "builder", "--apply").Out(), "send-aaaa0003")

	// withdrawn by its sender; another sender's note is not theirs to take
	setIssue("open", "v1")
	hold("send-aaaa0004", "operator", "64 is yours", "me/tidy#64", "open|v1", time.Minute)
	hold("send-aaaa0005", "lead", "65 is yours", "me/tidy#65", "open|v1", time.Minute)
	withdrawals(t, env, run)
	if r := run("agent", "send", "--held", "builder", "--apply"); !strings.Contains(r.Out(), "nothing is held for builder") || starts() != 0 {
		t.Errorf("a withdrawn note woke the builder: exit %d:\n%s", r.Code, r.Out())
	}

	// the control: a note whose ticket stands, young, is delivered
	hold("send-aaaa0006", "hub", "66 is yours", "me/tidy#66", "open|v1", time.Minute)
	if r := run("agent", "send", "--held", "builder", "--apply"); r.Code != 0 || starts() != 1 || !strings.Contains(calls(t, env), "66 is yours") {
		t.Fatalf("the note whose ticket stands: exit %d:\n%s\n%s", r.Code, r.Out(), calls(t, env))
	}
	if c := calls(t, env); strings.Contains(c, "62 is yours") || strings.Contains(c, "63 is yours") || strings.Contains(c, "a day old") || strings.Contains(c, "64 is yours") || strings.Contains(c, "65 is yours") {
		t.Errorf("a dropped note reached the builder's start:\n%s", c)
	}
}

// withdrawals is the sender's and the operator's share of the test: a list of
// what is held, and who may take a note back.
func withdrawals(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	t.Helper()
	if r := run("agent", "send", "builder", "--held", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "send-aaaa0004") || !strings.Contains(r.Out(), "send-aaaa0005") {
		t.Fatalf("the operator's list: exit %d:\n%s", r.Code, r.Out())
	}
	env["SKEIN_AGENT"] = "builder" // under the lead, and over nobody
	if r := run("agent", "send", "builder", "--withdraw", "send-aaaa0004", "--apply"); r.Code == 0 || !strings.Contains(r.Out(), "only its sender") {
		t.Errorf("a withdrawal of another's note: exit %d:\n%s", r.Code, r.Out())
	}
	env["SKEIN_AGENT"] = "lead"
	if r := run("agent", "send", "builder", "--withdraw", "send-aaaa0005", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "withdrew the note send-aaaa0005") {
		t.Fatalf("the sender's withdrawal: exit %d:\n%s", r.Code, r.Out())
	}
	delete(env, "SKEIN_AGENT")
	if r := run("agent", "send", "builder", "--withdraw", "send-aaaa0004", "--apply"); r.Code != 0 {
		t.Fatalf("the operator's withdrawal: exit %d:\n%s", r.Code, r.Out())
	}
}
