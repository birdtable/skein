package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/ledgercheck"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A history is whole only where every chain and every line it was anchored at
// holds; a change names its line and computer, and one not read is unread.
//
// What it costs when this fails: a changed history reads as whole in the app,
// or one nobody could read does.
func TestAHistorySaysWholeOnlyWhereItHolds(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLedger and anchoring.Door
	s := &appSource{d: envDirs(t)}
	swap(t, &anchoring.Door, nil)
	whole := box3(t)
	for _, c := range []struct {
		door engineLedger
		says string
	}{
		{engineLedger{lines: whole}, "whole, 3 lines"},
		{engineLedger{}, "no lines yet"},
		{engineLedger{err: spec.ErrEngineDown}, "unread: the Engine isn't running"},
		{engineLedger{err: context.DeadlineExceeded}, "unread: it took too long"},
		{engineLedger{err: errors.New("the door closed")}, "unread: the door closed"},
	} {
		swap(t, &EngineLedger, func(string) spec.EngineLedger { return c.door })
		if got, bad := s.history(t.Context(), "acme"); got != c.says || bad {
			t.Errorf("it says %q, a fault %v, not %q", got, bad, c.says)
		}
	}
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	for _, c := range []struct {
		chains []ledgercheck.ChainReport
		says   string
	}{
		{[]ledgercheck.ChainReport{{Machine: "box", Lines: 9, Breaks: &ledgercheck.Break{Line: 4}}, {Machine: "mac", Lines: 2}}, "changed at line 4 on box · skein fleet history --check --fleet acme says more"},
		{[]ledgercheck.ChainReport{{Machine: "box", Lines: 9, Anchors: []ledgercheck.Anchor{{At: at, Holds: true}, {At: at}}}}, "changed since 7 Dec 10:00 on box · skein fleet history --check --fleet acme says more"},
	} {
		if got, bad := historyWords(ledgercheck.Report{Project: "acme", Chains: c.chains}); got != c.says || !bad {
			t.Errorf("it says %q, a fault %v, not %q", got, bad, c.says)
		}
	}
}

// Each watched folder has its line, and one not reached in time is unread.
//
// What it costs when this fails: the folder that fills the disk is missing from
// the list that was made to show it.
func TestAWatchedFolderNotReachedIsUnread(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	size := func(string) string { cancel(); return "3.1 GiB" }
	var got []string
	for _, l := range watchedLines(ctx, []string{"/a", "/b"}, size, strings.ToUpper) {
		got = append(got, strings.Join(strings.Fields(l.Text), " "))
	}
	if want := []string{"3.1 GiB /A", "not read: it took too long /B"}; !slices.Equal(got, want) {
		t.Errorf("the folders are %q, not %q", got, want)
	}
}
