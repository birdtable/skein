package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A note held for an agent whose session is starting says it waits for the
// bind, which delivers it; any other state keeps its note, and the inbox is
// read only for a starting agent. An inbox that can't be read says so,
// never 0.
//
// What it costs when this fails: a sender told "its hook has not delivered"
// for a session that has not bound yet falls back to a direct message,
// round the cap, or status hides the note waiting on the bind.
func TestHeldUntilBind(t *testing.T) {
	count := func(n int, err error) func() (int, error) { return func() (int, error) { return n, err } }
	for name, c := range map[string]struct {
		st   contract.State
		held func() (int, error)
		want string
	}{
		"one held":        {contract.Starting, count(1, nil), "1 note held until its session binds, which delivers it"},
		"two held":        {contract.Starting, count(2, nil), "2 notes held until its session binds, which delivers them"},
		"none held":       {contract.Starting, count(0, nil), "its note"},
		"bound and idle":  {contract.Idle, count(3, nil), "its note"},
		"inbox not given": {contract.Starting, nil, "its note"},
		"inbox unread":    {contract.Starting, count(0, errors.New("permission denied")), "its held notes could not be read (permission denied); its session's bind delivers what is held then"},
	} {
		if got := UntilBind(string(c.st), "its note", c.held); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	read := false
	UntilBind(string(contract.Working), "", func() (int, error) { read = true; return 1, nil })
	if read {
		t.Error("the inbox was read for an agent that is not starting")
	}
	if got := UntilBind(string(contract.Starting), "", count(1, nil)); !strings.Contains(got, "until its session binds") {
		t.Errorf("an empty note was kept: %q", got)
	}
}

// fakeInbox is spec.Inbox with a count a test sets, and an error it can be
// told to return.
type fakeInbox struct {
	n   int
	err error
}

func (f *fakeInbox) Post(context.Context, string, string, string, spec.InboxNote) error {
	f.n++
	return nil
}
func (f *fakeInbox) Pending(string, string, string) (int, error) { return f.n, f.err }

// HeldNotes reads the agent's own inbox through spec: none, one, how many,
// and unread never as none, whether the inbox could not be read or none is
// wired.
func TestHeldNotesSaysWhatTheInboxHolds(t *testing.T) {
	if got := HeldNotes(paths.Dirs{}, "acme", "builder-2"); got != "held notes unread" {
		t.Errorf("no inbox wired: %q", got)
	}
	f := &fakeInbox{}
	t.Cleanup(spec.RegisterInbox(f))
	if got := HeldNotes(paths.Dirs{}, "acme", "builder-2"); got != "no notes held" {
		t.Errorf("an empty inbox: %q", got)
	}
	for i, text := range []string{"take #12", "and #13"} {
		if err := f.Post(t.Context(), "", "acme", "builder-2", spec.InboxNote{ID: string(rune('a' + i)), At: time.Now(), From: "hub", Text: text}); err != nil {
			t.Fatal(err)
		}
		if want := []string{"1 note held", "2 notes held"}[i]; HeldNotes(paths.Dirs{}, "acme", "builder-2") != want {
			t.Errorf("after %d posts: %q, want %q", i+1, HeldNotes(paths.Dirs{}, "acme", "builder-2"), want)
		}
	}
	if n, err := Held(paths.Dirs{}, "acme", "builder-2"); n != 2 || err != nil {
		t.Errorf("Held: %d %v", n, err)
	}
	f.err = errors.New("permission denied")
	if got := HeldNotes(paths.Dirs{}, "acme", "builder-2"); got != "held notes unread" {
		t.Errorf("an inbox that failed: %q", got)
	}
}
