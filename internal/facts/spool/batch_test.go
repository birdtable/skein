package spool

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type batches [][]spec.SpoolEvent

func (b *batches) PutMachineEvents(_ context.Context, events []spec.SpoolEvent) error {
	*b = append(*b, events)
	return errors.New("no engine")
}

// A machine event is written to the spool at once and sent later with the
// others: when batchMost are held, and the rest at the Flush. A send that
// fails fails no append.
//
// What it costs when this fails: every outside call waits on the engine's
// socket, events never reach the database, or a command fails because no
// engine runs.
func TestMachineEventsAreSentInBatches(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var sent batches
	b := &Batch{To: &sent}
	for range batchMost + 2 {
		if err := b.AppendMachine(t.Context(), d, Event{Kind: "skein.edge", Src: "edges"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 1 || len(sent[0]) != batchMost {
		t.Fatalf("before the flush %d requests were sent, want one of %d", len(sent), batchMost)
	}
	b.Flush(t.Context())
	b.Flush(t.Context())
	if len(sent) != 2 || len(sent[1]) != 2 {
		t.Fatalf("after the flushes %d requests were sent, want a second of the 2 left", len(sent))
	}
	dir, err := MachineDir(d)
	if err != nil {
		t.Fatal(err)
	}
	lines, _, err := ReadFrom(Day(dir, sent[0][0].TS), 0)
	if err != nil || len(lines) != batchMost+2 {
		t.Errorf("the spool holds %d lines (%v), want %d", len(lines), err, batchMost+2)
	}
}
