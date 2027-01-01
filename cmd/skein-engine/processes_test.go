//go:build cgo

package main

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An engine-run answer does not wait for a process table the system holds, as
// a loaded Mac does for seconds: it lists the Engine alone, its RSS unread,
// and asks the system no second time while the first read is out.
//
// What it costs when this fails: status and every other reader of engine-run
// wait with the system, and give up on an Engine that is well.
func TestAHeldProcessTableHoldsNoEngineRunAnswer(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	r := &processReader{wait: 10 * time.Millisecond, read: func() (spec.ProcTable, error) {
		reads.Add(1)
		<-held
		return nil, nil
	}}
	answered := make(chan []spec.EngineProcess, 2)
	go func() {
		answered <- r.processes()
		answered <- r.processes()
	}()
	for range 2 {
		select {
		case got := <-answered:
			if len(got) != 1 || got[0].Role != spec.ProcessEngine || got[0].RSS != nil {
				t.Fatalf("with the table held the processes are %+v, want the Engine alone with no RSS", got)
			}
			if why := strings.Join(got[0].Unread, "; "); !strings.Contains(why, "no process table within") {
				t.Errorf("unread says %q, want that the table did not come", why)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no answer while the process table is held")
		}
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("the system was asked for its table %d times while one read was out, want 1", n)
	}
}
