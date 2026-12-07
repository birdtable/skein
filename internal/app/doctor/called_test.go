package doctor

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// machineRows is skein-engine's read of the machine's events: the rows it
// holds, or why it does not answer, and the kinds it was asked for.
type machineRows struct {
	rows  []spec.SpoolEvent
	err   error
	asked *[]string
}

func (m machineRows) MachineEventsOfKind(_ context.Context, kind string, _, _ time.Time) ([]spec.SpoolEvent, error) {
	*m.asked = append(*m.asked, kind)
	return m.rows, m.err
}

// edgeEvent is an outside call of op as the recorder writes it, with id.
func edgeEvent(id, op string, ts time.Time) spec.SpoolEvent {
	return spec.SpoolEvent{ID: id, TS: ts, Kind: spec.Kind("git", op), Src: "edges",
		Data: map[string]any{"adapter": "git", "op": op, "start": ts.Format(time.RFC3339), "duration_ns": 1, "outcome": "ok"}}
}

// The outside calls are the machine's spool lines with skein-engine's rows
// of its edge events beside them, each event once by its id: a call in both
// is one call, and a call only the Engine holds is read. An Engine that does
// not answer is said unread and the lines are read all the same; with no
// read wired the lines alone are read, and nothing is said.
//
// What it costs when this fails: doctor counts each call twice while both
// hold it, misses the calls only the Engine holds once the spool is gone, or
// reads an Engine that is down as a machine that called nothing.
func TestTheCallsAreTheLinesWithTheEnginesRowsEachOnce(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	both, lineOnly, rowOnly := edgeEvent("e1", "fetch", at(5)), edgeEvent("e2", "push", at(6)), edgeEvent("e3", "clone", at(6).Add(time.Minute))
	for _, e := range []spec.SpoolEvent{both, lineOnly} {
		if err := spool.AppendMachine(d, e); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	ops := func(cs []spec.Edge) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Op)
		}
		return out
	}
	since, now := at(0), at(7)
	got, unread := called(context.Background(), d, machineRows{rows: []spec.SpoolEvent{both, rowOnly}, asked: &asked}, since, now)
	if !slices.Equal(ops(got), []string{"fetch", "push", "clone"}) || len(unread) != 0 {
		t.Errorf("lines and rows: %v, unread %v; want each call once, oldest first", ops(got), unread)
	}
	if !slices.Equal(asked, []string{spec.EdgeKindPrefix}) {
		t.Errorf("asked the Engine for %q, want the edge events' family", asked)
	}
	got, unread = called(context.Background(), d, machineRows{err: spec.ErrEngineDown, asked: &asked}, since, now)
	if !slices.Equal(ops(got), []string{"fetch", "push"}) || len(unread) != 1 || !strings.Contains(unread[0], "skein-engine") ||
		!strings.Contains(unread[0], spec.ErrEngineDown.Error()) {
		t.Errorf("an Engine down: %v, unread %v; want the lines, and the Engine said unread", ops(got), unread)
	}
	if got, unread = called(context.Background(), d, nil, since, now); !slices.Equal(ops(got), []string{"fetch", "push"}) || len(unread) != 0 {
		t.Errorf("no read wired: %v, unread %v; want the lines alone", ops(got), unread)
	}
}
