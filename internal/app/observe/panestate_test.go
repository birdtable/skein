package observe_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A started agent with no session record is what its pane says it is, in
// status and in the app alike: gone or held, at the trust dialog or not, just
// started or long since, and unknown, with why, where nothing says (B-630).
//
// What it costs when this fails: the app calls an agent that waits at a
// dialog in its pane stopped, or one that ended by itself crashed, while
// skein agent says otherwise, and a person starts or leaves the wrong one.
func TestADeadPaneReadsTheSameEverywhere(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the environment (t.Setenv)
	gone := func(exit *int) *observe.Pane {
		return &observe.Pane{Hold: spec.Holding{Is: spec.HoldGone, Exit: exit}}
	}
	held := &observe.Pane{Hold: spec.Holding{Is: spec.HoldHeld}}
	const root, young = "/acme-home", 10 * time.Second
	const trust = contract.NeedTrust + ": " + root
	const noRecord = "no session record, and whether its pane still runs "
	const noRound = "its stored row does not say: no round has read its pane in this run"
	for _, s := range []situation{ //nolint:paralleltest // serial: as its test
		{name: "gone with exit 0", pane: gone(new(0)), want: answer{contract.Exited, ""}, note: "its process exited 0 on its own"},
		{name: "gone with exit 1", pane: gone(new(1)), want: answer{contract.StoppedUnexpectedly, ""}},
		{name: "gone, its exit unread", pane: gone(nil), want: answer{contract.StoppedUnexpectedly, ""}},
		{name: "gone just after its start", ago: young, pane: gone(new(1)), want: answer{contract.StoppedUnexpectedly, ""}},
		{name: "held just after its start", ago: young, pane: held, want: answer{contract.Starting, ""}},
		{name: "held", pane: held, want: answer{contract.WaitingOnYou, ""}, note: contract.AtDialog},
		{name: "no round yet, just after its start", ago: young, want: answer{contract.Starting, ""}},
		{name: "no round yet", want: answer{contract.Unknown, noRecord + noRound}},
		{name: "the launcher gave no answer", pane: &observe.Pane{Err: errors.New("no answer")},
			want: answer{contract.Unknown, noRecord + "the launcher could not say: no answer"}},
		{name: "no row read", rowsDown: errors.New("skein is not up"),
			want: answer{contract.Unknown, noRecord + "its stored row does not say: skein is not up"}},
		{name: "at the trust dialog, gone with exit 0", untrusted: root, pane: gone(new(0)),
			want: answer{contract.StoppedUnexpectedly, ""}, note: "its process exited 0 before it had a conversation; " + trust},
		{name: "at the trust dialog, its exit unread", untrusted: root, pane: gone(nil),
			want: answer{contract.StoppedUnexpectedly, ""}, note: "its process ended before it had a conversation; " + trust},
		{name: "at the trust dialog, held", untrusted: root, pane: held, want: answer{contract.WaitingOnYou, ""}, note: trust},
		{name: "at the trust dialog, held just after its start", ago: young, untrusted: root, pane: held, want: answer{contract.WaitingOnYou, ""}, note: trust},
		{name: "at the trust dialog, no round yet", untrusted: root, note: trust,
			want: answer{contract.Unknown, "at Claude's trust dialog unless its process ended, and " + noRound}},
	} {
		t.Run(s.name, func(t *testing.T) {
			s.ledger = []string{ledger.Started}
			status, view, notes := s.said(t)
			if got := (answer{status.State, status.Why}); got != s.want || status.Note != s.note {
				t.Errorf("status says %+v, noting %q, want %+v, noting %q", got, status.Note, s.want, s.note)
			}
			if got := strings.Join(notes, "; "); view != s.want || got != s.note {
				t.Errorf("the app says %+v, noting %q, want %+v, noting %q", view, got, s.want, s.note)
			}
		})
	}
}
