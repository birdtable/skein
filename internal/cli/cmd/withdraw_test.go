package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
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
