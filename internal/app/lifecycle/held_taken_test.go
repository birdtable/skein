package lifecycle

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// send's closing line says a note its receiver's hook took was delivered,
// one still in the inbox is waiting there, not read yet, and an inbox it
// could not read is neither (#4809).
//
// What it costs when this fails: a sender reads "handed to its hook" either
// way and cannot tell a note the receiver has from one it never took.
func TestTakenSaysDeliveredOrWaiting(t *testing.T) { //nolint:paralleltest // serial: it registers the process's inbox
	f := &fakeInbox{n: 1}
	t.Cleanup(spec.RegisterInbox(f))
	if got := Taken(paths.Dirs{}, "acme", "builder", "the note held for it"); !strings.HasPrefix(got, "waiting in builder's inbox (not read yet): ") {
		t.Errorf("a note still held: %q", got)
	}
	f.n = 0
	if got := Taken(paths.Dirs{}, "acme", "builder", "the note held for it"); got != "delivered to builder: its hook took the note held for it" {
		t.Errorf("a note the hook took: %q", got)
	}
	f.err = errors.New("engine down")
	if got := Taken(paths.Dirs{}, "acme", "builder", "the note held for it"); strings.Contains(got, "delivered") || !strings.Contains(got, "unread") {
		t.Errorf("an unread inbox: %q, want it said unread", got)
	}
}

// status counts each seat's notes waiting in its inbox, not read yet, and
// says nothing for an empty inbox (#4809).
//
// What it costs when this fails: a lead cannot see which seat sits on notes
// it never read.
func TestWithWaitingCountsUnreadNotes(t *testing.T) { //nolint:paralleltest // serial: it registers the process's inbox
	f := &fakeInbox{n: 2}
	t.Cleanup(spec.RegisterInbox(f))
	if got := WithWaiting("idle", paths.Dirs{}, "acme", "builder"); got != "idle; 2 notes waiting (not read yet)" {
		t.Errorf("two waiting: %q", got)
	}
	f.n = 1
	if got := WithWaiting("", paths.Dirs{}, "acme", "builder"); got != "1 note waiting (not read yet)" {
		t.Errorf("one waiting: %q", got)
	}
	f.n = 0
	if got := WithWaiting("idle", paths.Dirs{}, "acme", "builder"); got != "idle" {
		t.Errorf("none waiting: %q", got)
	}
}
