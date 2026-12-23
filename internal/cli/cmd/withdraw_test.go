package cmd

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
)

// a note skein files in a lead's name, such as its own notice, is held
// with that lead as its sender, and the lead withdraws it as it does its own;
// another agent still may not.
//
// What it costs when this fails: the note stays held with no one able to take
// it back, and the lead's idle check raises it every 15 minutes for a day.
func TestANoteSkeinFiledInALeadsNameIsTheLeadsToWithdraw(t *testing.T) {
	p := newProject(t, dispatchRoster)
	dryRun(t, false)
	const id = "01M8MRKRS68V5AZSV76P9E7DNK"
	if err := inbox.Post(t.Context(), envDirs(t), "acme", "builder", inbox.Note{ID: id, At: time.Now().UTC(), From: "hub", Text: "a notice skein filed"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_AGENT", "builder")
	if out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Withdraw: id}) }); code == 0 {
		t.Errorf("an agent not named withdrew the lead's note:\n%s", out)
	}
	t.Setenv("SKEIN_AGENT", "hub")
	if out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Withdraw: id}) }); code != 0 {
		t.Fatalf("the lead could not withdraw it: exit %d\n%s", code, out)
	}
	if notes, _, err := inbox.Held(envDirs(t), "acme", "builder"); err != nil || len(notes) != 0 {
		t.Errorf("still held: %+v %v", notes, err)
	}
}

// A lead takes back a note another agent sent to an agent under it, one by its id or all
// at once, and the agent is not started for it. A note a person sent stays held, refused
// by its id and left by all, until a person takes it. A lead of another team is refused,
// and all from an agent that sent some takes its own alone. Each note taken has its line
// in the ledger, saying who sent it and who took it back.
//
// What it costs when this fails: a note whose work is over stays held for an agent no
// one but its sender can clear, so the lead has to wake the agent to be rid of it; or a
// lead throws away what a person said, and nobody holds the words.
func TestALeadWithdrawsTheNotesHeldForItsOwnReports(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, twoTeams)
	dryRun(t, false)
	d := envDirs(t)
	for i, from := range []string{"hub", "lead-b", "hub", "lead-b", "operator"} {
		n := inbox.Note{ID: "send-aaaa000" + string(rune('1'+i)), At: time.Now().UTC(), From: from, Text: "a note"}
		if err := inbox.Post(t.Context(), d, "acme", "a1", n); err != nil {
			t.Fatal(err)
		}
	}
	withdraw := func(as, id string) (string, int) {
		t.Helper()
		t.Setenv("SKEIN_AGENT", as)
		return capture(t, func() int { return Send(SendOptions{File: p.file, Name: "a1", Withdraw: id}) })
	}
	held := func(want ...string) {
		t.Helper()
		notes, _, err := inbox.Held(d, "acme", "a1")
		var got []string
		for _, n := range notes {
			got = append(got, n.ID)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("held = %q, %v; want %q", got, err, want)
		}
	}

	if out, code := withdraw("lead-b", "send-aaaa0001"); code == 0 || !strings.Contains(out, "a lead over a1") {
		t.Errorf("another team's lead took the hub's note: exit %d\n%s", code, out)
	}
	held("send-aaaa0001", "send-aaaa0002", "send-aaaa0003", "send-aaaa0004", "send-aaaa0005")
	if out, code := withdraw("lead-a", "send-aaaa0002"); code != 0 {
		t.Fatalf("a1's lead could not take one: exit %d\n%s", code, out)
	}
	held("send-aaaa0001", "send-aaaa0003", "send-aaaa0004", "send-aaaa0005")
	if out, code := withdraw("lead-b", "all"); code != 0 || !strings.Contains(out, "still held, not yours to withdraw: 3 notes, a person's among them") {
		t.Errorf("all, from the sender of one: exit %d\n%s", code, out)
	}
	held("send-aaaa0001", "send-aaaa0003", "send-aaaa0005")
	if out, code := withdraw("lead-b", "all"); code == 0 {
		t.Errorf("all, from another team's lead with none of its own:\n%s", out)
	}
	if out, code := withdraw("lead-a", "send-aaaa0005"); code == 0 || !strings.Contains(out, "was sent by a person") {
		t.Errorf("a1's lead took a person's note: exit %d\n%s", code, out)
	}
	if out, code := withdraw("lead-a", "all"); code != 0 || !strings.Contains(out, "1 note, a person's among them") {
		t.Fatalf("a1's lead takes all the agents sent: exit %d\n%s", code, out)
	}
	held("send-aaaa0005")
	if out, code := withdraw("lead-a", "all"); code == 0 {
		t.Errorf("all, with a person's note alone held:\n%s", out)
	}
	if out, code := withdraw("", "send-aaaa0005"); code != 0 {
		t.Fatalf("a person could not take their own: exit %d\n%s", code, out)
	}
	held()

	if s := p.starts(); len(s) != 0 {
		t.Errorf("a withdrawal started %q", s)
	}
	lines, _, err := ledger.Read(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, l := range lines {
		if l.Action == ledger.Dropped && l.Agent == "a1" {
			said = append(said, l.By+": "+l.Reason)
		}
	}
	want := []string{
		"lead-a: the note send-aaaa0002 from lead-b was dropped unread: withdrawn by lead-a",
		"lead-b: the note send-aaaa0004 from lead-b was dropped unread: withdrawn by lead-b",
		"lead-a: the note send-aaaa0001 from hub was dropped unread: withdrawn by lead-a",
		"lead-a: the note send-aaaa0003 from hub was dropped unread: withdrawn by lead-a",
		"operator: the note send-aaaa0005 from operator was dropped unread: withdrawn by operator",
	}
	if !slices.Equal(said, want) {
		t.Errorf("the ledger says\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
}
