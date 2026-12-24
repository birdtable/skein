package lifecycle

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A note sent to an agent that does not run, and that the send does not
// start, waits in its inbox, and its sender was told nothing it
// could act on. HeldLine is what send tells it, and
// HeldList is what status lists while the note waits: each note, who sent
// it and how long it has waited. A note that was delivered is in neither.

// HeldLine is what the sender of a note to agent is told when the note
// stays held: why is what keeps the agent down, in a word (parked,
// stopped, queued). A note delivered already is told nothing here, "".
func HeldLine(agent, why string, delivered bool) string {
	if delivered {
		return ""
	}
	return fmt.Sprintf("held: %s is %s, delivered on its next start", agent, why)
}

// HeldList is the lines status lists for the notes held for an agent:
// notes is what its inbox holds undelivered, read by the caller, and err
// why it could not be read, which is said, never an empty list. The
// oldest note comes first, each with its age at now.
func HeldList(notes []spec.InboxNote, err error, now time.Time) []string {
	if err != nil {
		return []string{"held notes unread: " + err.Error()}
	}
	notes = slices.Clone(notes)
	slices.SortStableFunc(notes, func(a, b spec.InboxNote) int { return a.At.Compare(b.At) })
	out := make([]string, 0, len(notes))
	for _, n := range notes {
		out = append(out, fmt.Sprintf("%s from %s, held %s", n.ID, n.From, age(now.Sub(n.At))))
	}
	return out
}

// age is d to the minute, "under a minute" below one: 2h5m, not 2h5m0s,
// and 2h, not 2h0m.
func age(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	s := strings.TrimSuffix(d.Truncate(time.Minute).String(), "0s")
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// HeldFor is HeldList for agent's inbox, read through the build's wired
// inbox, so the surface reads no inbox itself. A build that wired no inbox
// holds no notes and lists none; an inbox that cannot list its notes, or
// cannot be read, is said as unread.
func HeldFor(dirs paths.Dirs, project, agent string, now time.Time) []string {
	in, err := spec.WiredInbox()
	if err != nil {
		return nil
	}
	l, ok := in.(spec.InboxLister)
	if !ok {
		return HeldList(nil, errors.New("the inbox lists no notes"), now)
	}
	notes, err := l.Waiting(dirs.State, project, agent)
	return HeldList(notes, err, now)
}

// DownWord is the held line's word for what keeps an agent down: paused for
// a pause, stopped for a stop or a stand-down.
func DownWord(parked bool) string {
	if parked {
		return "paused"
	}
	return "stopped"
}

// WithHeld is note with each held note added, "held: send-1 from hub, held
// 2h5m", as status gives an agent's note.
func WithHeld(note string, held []string) string {
	for _, h := range held {
		note = strings.TrimPrefix(note+"; "+heldWord+h, "; ")
	}
	return note
}

// heldWord begins a held note's part of an agent's note.
const heldWord = "held: "

// WithoutHeld is note without what WithRunningHeld, WithHeld and WithWaiting
// added to it.
func WithoutHeld(note string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(note, "; "), saysHeld), "; ")
}

// HeldIn is the parts of note that WithoutHeld leaves out, each by itself.
func HeldIn(note string) []string {
	return slices.DeleteFunc(strings.Split(note, "; "), func(part string) bool { return !saysHeld(part) })
}

// saysHeld is whether a part of an agent's note is of the notes sent to it.
func saysHeld(part string) bool {
	return strings.HasPrefix(part, heldWord) || runningHeld.MatchString(part) || waiting.MatchString(part)
}

// HeldPhrase is the notes held for an agent as a sender is told of them:
// the note held for it, or the n notes held for it.
func HeldPhrase(n int) string {
	if n > 1 {
		return fmt.Sprintf("the %d notes held for it", n)
	}
	return "the note held for it"
}
