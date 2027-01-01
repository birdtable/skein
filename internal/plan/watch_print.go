package plan

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
)

// movesMost is the longest between two looks at files whose moves are told:
// what a lost notice, or a drive that sends none, can delay a round by. It is
// the safety round's own pace, which reads the same files.
const movesMost = time.Minute

// Told watches paths by the system's own notice, and is told once for all
// that moved there since it was last read. Nil is a path that can't be
// watched, so its caller looks on its own. Watching a path again changes
// nothing.
type Told func(paths []string) <-chan struct{}

// Moves is a trigger that fires when the print latest hands back has moved:
// the roster's tree, with every file its load read and every folder it
// looked in, machine.toml and the instruction files among them. It reads by
// stat alone, against the print as it was seen (Print.Seen): a
// file written just before the round read it is not a move until it is
// written again. A print that moved fires once, "changed: <path>";
// the next fires only once a round hands back a print of its own, so a
// file that keeps moving starts one round each round, not one each poll. A
// nil print, or one with no paths, fires nothing.
//
// It looks poll after told says a path moved, so a file written in pieces is
// one look, and a minute after the last look whatever was told. With no
// told, and while it waits on a round's own print, it looks each poll.
func Moves(poll time.Duration, latest func() *fingerprint.Print, told Told) Trigger {
	return func(ctx context.Context, ch chan<- Event) {
		m := moves{poll: poll, latest: latest, told: told}
		for m.look(ctx, ch) {
		}
	}
}

// moves is a Moves that runs: fired is the last print it started a round for.
type moves struct {
	poll   time.Duration
	latest func() *fingerprint.Print
	told   Told
	fired  *fingerprint.Print
}

// print is the latest print, nil where it fires nothing.
func (m *moves) print() *fingerprint.Print {
	if p := m.latest(); p != nil && p != m.fired && len(p.Paths()) > 0 {
		return p
	}
	return nil
}

// look looks at the files once and waits until the next look is due, false
// when ctx ends first.
func (m *moves) look(ctx context.Context, ch chan<- Event) bool {
	p := m.print()
	var moved <-chan struct{}
	if p != nil && m.told != nil { // before the look, so what moves after it is told
		moved = m.told(p.Paths())
	}
	if moved == nil {
		if !slept(ctx, m.poll) {
			return false
		}
		p = m.print()
	}
	if p != nil {
		if path, is := p.Seen().Moved(); is {
			send(ctx, ch, Event{Why: "changed: " + path})
			m.fired = p
			return true
		}
	}
	if moved == nil {
		return true
	}
	select {
	case <-ctx.Done():
		return false
	case <-moved:
		return slept(ctx, m.poll)
	case <-time.After(movesMost):
		return true
	}
}

// slept waits d, false when ctx ends first.
func slept(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
