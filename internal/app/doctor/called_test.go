package doctor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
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

// edgeEvent is an outside call of op as the recorder writes it, with id.
func edgeEvent(id, op string, ts time.Time) spec.SpoolEvent {
	return spec.SpoolEvent{ID: id, TS: ts, Kind: spec.Kind("git", op), Src: "edges",
		Data: map[string]any{"adapter": "git", "op": op, "start": ts.Format(time.RFC3339Nano), "duration_ns": 1, "outcome": "ok"}}
}

// The outside calls are the machine's spool lines, each a call, with
// skein-engine's sums of the spans the lines do not reach: before the
// oldest line and after the newest, each stopping a microsecond short of
// it, or the whole window where there is no line. A sum that is not an edge
// is said unread. An Engine that does not answer is said unread and the
// lines are read all the same; with no read wired the lines alone are read.
//
// What it costs when this fails: doctor counts each call twice while both
// hold it, misses the calls only the Engine holds once the spool is gone, or
// reads an Engine that is down as a machine that called nothing.
func TestTheCallsAreTheLinesWithTheEnginesSumsBeyondThem(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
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
	got, unread := CalledFrom(context.Background(), d, engineSums{sums: []spec.EventSum{sum("clone", 4, at(1))}, asked: &asked}, since, now)
	if count(got) != 4 || len(unread) != 0 || !slices.Equal(asked, []string{"skein.edge. 2026-01-08T00:00:00Z 2026-01-08T07:00:00Z"}) {
		t.Errorf("no line: %d calls, unread %v, asked %q; want the Engine's 4 over the whole window", count(got), unread, asked)
	}

	oldest, newest := at(5).Add(1500*time.Nanosecond), at(6)
	for _, e := range []spec.SpoolEvent{edgeEvent("e1", "fetch", oldest), edgeEvent("e2", "push", newest)} {
		if err := spool.AppendMachine(d, e); err != nil {
			t.Fatal(err)
		}
	}
	asked = nil
	odd := spec.EventSum{Kind: "skein.edge.git.blob", Count: 2, Latest: at(1)}
	got, unread = CalledFrom(context.Background(), d, engineSums{sums: []spec.EventSum{sum("clone", 4, at(1)), odd}, asked: &asked}, since, now)
	want := []string{
		"skein.edge. 2026-01-08T00:00:00Z 2026-01-08T05:00:00Z",
		"skein.edge. 2026-01-08T06:00:00.000001Z 2026-01-08T07:00:00Z",
	}
	if count(got) != 2+4+4 || !slices.Equal(asked, want) {
		t.Errorf("lines and sums: %d calls, asked %q; want the 2 lines and 4 from each span, asked\n%q", count(got), asked, want)
	}
	if len(unread) != 1 || !strings.Contains(unread[0], "4 events are not an edge") {
		t.Errorf("sums that are not an edge: unread %v", unread)
	}

	got, unread = CalledFrom(context.Background(), d, engineSums{err: spec.ErrEngineDown, asked: &asked}, since, now)
	if count(got) != 2 || len(unread) != 1 || !strings.Contains(unread[0], "skein-engine") || !strings.Contains(unread[0], spec.ErrEngineDown.Error()) {
		t.Errorf("an Engine down: %d calls, unread %v; want the lines, and the Engine said unread", count(got), unread)
	}
	if got, unread = CalledFrom(context.Background(), d, nil, since, now); count(got) != 2 || len(unread) != 0 {
		t.Errorf("no read wired: %d calls, unread %v; want the lines alone", count(got), unread)
	}
}

// The Engine is asked only on a machine that has its database: with none it
// never held a call here, and the spool's lines are the whole record.
//
// What it costs when this fails: doctor --edges says skein-engine unread
// and exits failed on every machine that never ran it.
func TestTheEngineIsAskedOnlyWhereItsDatabaseIs(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if spool.DatabaseThere(d) {
		t.Errorf("no machine database: the Engine would be asked")
	}
	p, err := d.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !spool.DatabaseThere(d) {
		t.Errorf("a machine database at %s: the Engine would not be asked", p)
	}
}
