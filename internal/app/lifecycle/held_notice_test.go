package lifecycle

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A note that stays held tells its sender why and when it is delivered, in
// the ticket's words; a delivered note tells it nothing.
//
// What it costs when this fails: a sender is told nothing of a note that
// waits for a start, and sends it again round the cap, or is told a
// delivered note is held and waits for nothing.
func TestTheHeldLineIsForANoteThatWaits(t *testing.T) {
	if got := HeldLine("researcher-2", "parked", false); got != "held: researcher-2 is parked, delivered on its next start" {
		t.Errorf("a held note: %q", got)
	}
	if got := HeldLine("builder", "stopped", false); got != "held: builder is stopped, delivered on its next start" {
		t.Errorf("a stopped agent's note: %q", got)
	}
	if got := HeldLine("researcher-2", "parked", true); got != "" {
		t.Errorf("a delivered note: %q", got)
	}
}

// Status lists each held note with its sender and its age, the oldest
// first; an inbox that holds none lists none, and one that can't be read
// says so, never an empty list.
//
// What it costs when this fails: a note held for days looks as fresh as one
// sent a minute ago, or an unread inbox reads as one that holds nothing.
func TestHeldListGivesEachNoteItsAge(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	notes := []spec.InboxNote{
		{ID: "send-2", From: "lead-1", At: now.Add(-30 * time.Second)},
		{ID: "send-1", From: "hub", At: now.Add(-(2*time.Hour + 5*time.Minute + 40*time.Second))},
		{ID: "send-3", From: "hub", At: now.Add(-3 * time.Minute)},
		{ID: "send-0", From: "operator", At: now.Add(-26 * time.Hour)},
	}
	want := []string{"send-0 from operator, held 26h", "send-1 from hub, held 2h5m", "send-3 from hub, held 3m", "send-2 from lead-1, held under a minute"}
	if got := HeldList(notes, nil, now); !slices.Equal(got, want) {
		t.Errorf("held:\n got %q\nwant %q", got, want)
	}
	if notes[0].ID != "send-2" {
		t.Error("HeldList sorted the caller's notes in place")
	}
	if got := HeldList(nil, nil, now); len(got) != 0 {
		t.Errorf("none held: %q", got)
	}
	if got := HeldList(nil, errors.New("the Engine: connection refused"), now); !slices.Equal(got, []string{"held notes unread: the Engine: connection refused"}) {
		t.Errorf("unread: %q", got)
	}
}

type listed struct{ notes []spec.InboxNote }

func (listed) Post(context.Context, string, string, string, spec.InboxNote) error { return nil }
func (l listed) Pending(string, string, string) (int, error)                      { return len(l.notes), nil }
func (l listed) Waiting(string, string, string) ([]spec.InboxNote, error)         { return l.notes, nil }

type unlisted struct{}

func (unlisted) Post(context.Context, string, string, string, spec.InboxNote) error { return nil }
func (unlisted) Pending(string, string, string) (int, error)                        { return 0, nil }

// Status reads the held notes through the inbox the build wired: a build
// that wired none holds none and lists none, and an inbox that cannot list
// its notes is said as unread, never as none.
//
// What it costs when this fails: every agent's status in a build with no
// inbox says its notes are unread, or one whose inbox cannot list says it
// holds nothing while notes wait.
func TestHeldForReadsTheWiredInbox(t *testing.T) {
	now := time.Date(2026, 11, 3, 4, 0, 0, 0, time.UTC)
	if got := HeldFor(paths.Dirs{}, "acme", "builder", now); got != nil {
		t.Errorf("no inbox wired: %q, want nothing", got)
	}
	restore := spec.RegisterInbox(listed{[]spec.InboxNote{{ID: "send-1", At: now.Add(-5 * time.Minute), From: "hub"}}})
	if got := HeldFor(paths.Dirs{}, "acme", "builder", now); !slices.Equal(got, []string{"send-1 from hub, held 5m"}) {
		t.Errorf("a wired inbox: %q", got)
	}
	restore()
	defer spec.RegisterInbox(unlisted{})()
	if got := HeldFor(paths.Dirs{}, "acme", "builder", now); len(got) != 1 || got[0] != "held notes unread: the inbox lists no notes" {
		t.Errorf("an inbox that cannot list: %q", got)
	}
}

// WithoutHeld takes out of an agent's note what WithRunningHeld, WithHeld and
// WithWaiting put there, and nothing else, so status can say the notes held now
// over a note a round wrote.
//
// What it costs when this fails: a note taken since the round still reads as
// held, one held twice is listed twice, or the agent's own note is lost.
func TestWithoutHeldTakesOutOnlyTheHeldNotes(t *testing.T) { //nolint:paralleltest // serial: it registers the process's inbox
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	defer spec.RegisterInbox(listed{[]spec.InboxNote{
		{ID: "send-1", At: now.Add(-5 * time.Minute), From: "hub"},
		{ID: "send-2", At: now, From: "operator"},
	}})()
	for _, own := range []string{"", "parked for room", "on 101; its branch is held: no; running, but slow"} {
		note := WithHeld(WithRunningHeld(paths.Dirs{}, own, "acme", "builder", true, now), HeldFor(paths.Dirs{}, "acme", "builder", now))
		note = WithWaiting(note, paths.Dirs{}, "acme", "builder")
		if !strings.Contains(note, "held: send-1") || !strings.HasSuffix(note, "; 2 notes waiting (not read yet)") {
			t.Fatalf("%q was given no held notes: %q", own, note)
		}
		if got := WithoutHeld(note); got != own {
			t.Errorf("WithoutHeld(%q) = %q, want %q", note, got, own)
		}
	}
	unread := WithHeld("idle", HeldList(nil, errors.New("the Engine: no answer"), now))
	if got := WithoutHeld(unread); got != "idle" {
		t.Errorf("WithoutHeld(%q) = %q, want idle", unread, got)
	}
}
