package doctor

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// engineSums is skein-engine's read of the sums of the machine's events:
// the sums it answers each ask with, or why it does not answer, and the
// kinds and spans it was asked for.
type engineSums struct {
	sums  []spec.EventSum
	err   error
	asked *[]string
}

func (m engineSums) MachineEventSums(_ context.Context, kind string, from, to time.Time) ([]spec.EventSum, error) {
	*m.asked = append(*m.asked, kind+" "+from.Format(time.RFC3339Nano)+" "+to.Format(time.RFC3339Nano))
	return m.sums, m.err
}

// The outside calls are skein-engine's sums of the machine's rows over the
// whole window, asked once. A sum that is not an edge is said unread, and
// so is an Engine that does not answer or no read wired.
//
// What it costs when this fails: doctor reads an Engine that is down, or a
// build that wired no read, as a machine that called nothing.
func TestTheCallsAreTheEnginesSums(t *testing.T) {
	t.Parallel()
	since, now := at(0), at(7)
	sum := func(op string, n int, latest time.Time) spec.EventSum {
		return spec.EventSum{Kind: spec.Kind("git", op), Adapter: "git", Op: op, Outcome: spec.OutcomeOK, Count: n, Latest: latest}
	}
	count := func(ss []spec.EventSum) int {
		n := 0
		for _, s := range ss {
			n += s.Count
		}
		return n
	}
	var asked []string
	odd := spec.EventSum{Kind: "skein.edge.git.blob", Count: 2, Latest: at(1)}
	got, unread := CalledFrom(context.Background(), engineSums{sums: []spec.EventSum{sum("clone", 4, at(1)), sum("fetch", 3, at(5)), odd}, asked: &asked}, since, now)
	if count(got) != 7 || !slices.Equal(asked, []string{"skein.edge. 2026-01-08T00:00:00Z 2026-01-08T07:00:00Z"}) {
		t.Errorf("the sums: %d calls, asked %q; want the Engine's 7 over the whole window, asked once", count(got), asked)
	}
	if len(unread) != 1 || !strings.Contains(unread[0], "2 events are not an edge") {
		t.Errorf("sums that are not an edge: unread %v", unread)
	}

	got, unread = CalledFrom(context.Background(), engineSums{err: spec.ErrEngineDown, asked: &asked}, since, now)
	if count(got) != 0 || len(unread) != 1 || !strings.Contains(unread[0], spec.EngineTitle) || !strings.Contains(unread[0], spec.ErrEngineDown.Error()) {
		t.Errorf("an Engine down: %d calls, unread %v; want none, and the Engine said unread", count(got), unread)
	}
	if got, unread = CalledFrom(context.Background(), nil, since, now); count(got) != 0 || len(unread) != 1 || !strings.Contains(unread[0], "no read of it is wired") {
		t.Errorf("no read wired: %d calls, unread %v; want none, said unread", count(got), unread)
	}
}
