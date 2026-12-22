// Package anchoring is the Orchestrator's round that sends the head of a
// fleet's chain outside: it asks the anchor the roster names when its
// cadence is due, and writes one anchors row for each answer, or a gap with
// the reason when none came. It only reads the chain, so an anchor that is
// slow or down never holds a ledger line back.
package anchoring

import (
	"context"
	"fmt"
	"strings"
	"time"

	redact "github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxReason is the most of a failure kept as a gap's reason.
const maxReason = 300

// writeWait bounds the row's write, which is made even where the round's
// own time ran out on a slow anchor.
const writeWait = 10 * time.Second

// A Round is what one fleet's anchoring on this machine needs. A nil Anchor
// is a roster that names none: the round then does nothing.
type Round struct {
	Machine string
	Anchor  spec.Anchor
	// Kind is the anchor_kind its rows name.
	Kind  string
	Every time.Duration
	// Keep keeps a receipt where it can be checked again, and answers the
	// pointer its row holds.
	Keep   func(context.Context, spec.Receipt) (string, error)
	Record spec.AnchorRecord
	Now    func() time.Time
	// Next, when set, is told when to run again: when a send comes due, or
	// Every from now where nothing yet waits for one or the state is unread.
	Next func(time.Time)
}

// Run is one round. It asks nothing where the roster names no anchor, the
// chain is empty, the newest row is younger than Every, or the newest row
// is a receipt for the head the chain still has. A failed send is not an
// error of Run: it is the gap row, tried again when Every has passed. Run's
// error is the record's: the state it could not read or the row it could
// not write.
func (r Round) Run(ctx context.Context) error {
	if r.Anchor == nil {
		return nil
	}
	next := r.Now().Add(r.Every)
	if r.Next != nil {
		defer func() { r.Next(next) }()
	}
	state, err := r.Record.AnchorState(ctx, r.Machine)
	if err != nil {
		return fmt.Errorf("read what to anchor: %w", err)
	}
	now := r.Now()
	if !r.due(state, now) {
		if at, waits := Next(state, r.Every); waits {
			next = at
		}
		return nil
	}
	row := spec.AnchorRow{Machine: r.Machine, At: now, Head: state.Head, Kind: r.Kind}
	if pointer, err := r.send(ctx, state.Head); err != nil {
		row.Reason = reason(err)
	} else {
		row.Receipt = pointer
	}
	put, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeWait)
	defer cancel()
	if err := r.Record.PutAnchor(put, row); err != nil {
		return fmt.Errorf("write the anchor of line %d: %w", state.Head.Seq, err)
	}
	return nil
}

// due is whether state asks for a send at now.
func (r Round) due(state spec.AnchorState, now time.Time) bool {
	at, waits := Next(state, r.Every)
	return waits && !now.Before(at)
}

// Next is when state next asks for a send, every past its newest row, and
// false where it asks for none: an empty chain, or a head already anchored.
// The zero time is now: the chain was never anchored.
func Next(state spec.AnchorState, every time.Duration) (time.Time, bool) {
	last := state.Last
	switch {
	case state.Head.Seq == 0:
		return time.Time{}, false
	case last == nil:
		return time.Time{}, true
	case last.Receipt != "" && last.Head == state.Head:
		return time.Time{}, false
	}
	return last.At.Add(every), true
}

// send asks the anchor to fix head and keeps what came back.
func (r Round) send(ctx context.Context, head spec.Head) (string, error) {
	receipt, err := r.Anchor.Anchor(ctx, head)
	if err != nil {
		return "", err
	}
	return r.Keep(ctx, receipt)
}

// reason is err as a gap's row holds it: redacted before it is cut, one
// line, no longer than maxReason bytes.
func reason(err error) string {
	s := strings.Join(strings.Fields(redact.Shapes().String(err.Error())), " ")
	if len(s) > maxReason {
		s = strings.ToValidUTF8(s[:maxReason], "")
	}
	if s == "" {
		return "the anchor failed and said nothing"
	}
	return s
}
