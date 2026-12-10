package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// send's closing line says a note its receiver's hook took was delivered,
// and one still in the inbox is waiting there, not read yet (#4809).
//
// What it costs when this fails: a sender reads "handed to its hook" either
// way and cannot tell a note the receiver has from one it never took.
func TestSendSaysDeliveredOrWaiting(t *testing.T) { //nolint:paralleltest // serial: it sets the environment (t.Setenv)
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, isolate.TempDir(t))
	}
	d := envDirs(t)
	if err := inbox.Post(d, "acme", "builder", inbox.Note{From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatal(err)
	}
	if got := taken(d, "acme", "builder", "the note held for it"); !strings.HasPrefix(got, "waiting in builder's inbox (not read yet): ") {
		t.Errorf("a note still held: %q, want it waiting in builder's inbox", got)
	}
	_, mark, _ := inbox.Held(d, "acme", "builder")
	if err := inbox.TakeTo(d, "acme", "builder", mark); err != nil {
		t.Fatal(err)
	}
	if got := taken(d, "acme", "builder", "the note held for it"); got != "delivered to builder: its hook took the note held for it" {
		t.Errorf("a note the hook took: %q, want it delivered", got)
	}
}

// status counts each seat's notes waiting in its inbox, not read yet, and
// says none for a seat with an empty inbox (#4809).
//
// What it costs when this fails: a lead cannot see which seat sits on notes
// it never read.
func TestStatusCountsEachSeatsUnreadNotes(t *testing.T) { //nolint:paralleltest // serial: it sets the environment (t.Setenv)
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, isolate.TempDir(t))
	}
	d := envDirs(t)
	for _, text := range []string{"one", "two"} {
		if err := inbox.Post(d, "acme", "builder", inbox.Note{From: "hub", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	r := StatusReport{dirs: d, Agents: []AgentStatus{{Name: "builder"}, {Name: "hub"}}}
	markWaiting(&formation.Formation{Project: "acme"}, &r)
	if b := r.Agents[0]; b.Waiting != 2 || b.WaitingUnread != "" || !strings.Contains(b.columns(), ", 2 notes waiting (not read yet)") {
		t.Errorf("builder: waiting %d, unread %q, columns %q: want 2 notes waiting", b.Waiting, b.WaitingUnread, b.columns())
	}
	if h := r.Agents[1]; h.Waiting != 0 || h.columns() != "" {
		t.Errorf("hub: waiting %d, columns %q: want nothing said", h.Waiting, h.columns())
	}
	if w := (AgentStatus{WaitingUnread: "engine down"}).waiting(); w != "inbox unread" {
		t.Errorf("an unread inbox: %q, want it said unread, never 0", w)
	}
}
