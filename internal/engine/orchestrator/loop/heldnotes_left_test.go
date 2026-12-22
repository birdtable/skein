package loop

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// steppedMail is a Mail whose writes are acts of the step, as the machine's
// are, and which records them; in runs inside each drop.
type steppedMail struct {
	Mail
	did []string
	in  func()
}

func (m *steppedMail) wrote(ctx context.Context, what string, in func()) error {
	return step.Act(ctx, func(context.Context) error {
		in()
		m.did = append(m.did, what)
		return nil
	})
}

func (m *steppedMail) Drop(ctx context.Context, _, _, _, _ string, _ time.Time) error {
	return m.wrote(ctx, "drop", m.in)
}

func (m *steppedMail) Dropped(ctx context.Context, _, _ string, _ Note, _ Out) {
	_ = m.wrote(ctx, "line", func() {})
}

// A held note is dropped with its ledger line or not at all: a step left as
// the drop is made still writes the line, and one left before drops nothing.
//
// What it costs when this fails: a note is gone from an inbox unread and
// nothing says who took it out or why.
func TestADropIsNotPartedFromItsLine(t *testing.T) {
	t.Parallel()
	crew := func(m Mail) *Crew {
		return &Crew{Roster: &formation.Formation{Project: "acme"}, Mail: m, By: formation.Operator,
			Say: func(string, ...any) {}, Dry: func() bool { return false }, Now: time.Now}
	}
	n := Note{ID: "send-1", From: "builder-2"}
	before := &steppedMail{in: func() {}}
	if crew(before).dropHeld(leftstep.Context(t), "builder-2", n, "old") || len(before.did) != 0 {
		t.Errorf("a step that was left did %v, want nothing", before.did)
	}
	left := make(chan struct{})
	during := &steppedMail{in: func() { <-left }}
	err := step.Run(t.Context(), step.Limits{Limit: 50 * time.Millisecond, Late: func(int) { close(left) }}, func(ctx context.Context) error {
		crew(during).dropHeld(ctx, "builder-2", n, "old")
		return nil
	})
	if !errors.Is(err, step.ErrLeft) || !slices.Equal(during.did, []string{"drop", "line"}) {
		t.Errorf("a step left as it dropped: %v, did %v, want the drop and its line", err, during.did)
	}
}
