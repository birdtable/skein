package main

import (
	"fmt"
	"os"
	"slices"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// tableWait is how long an engine-run answer waits for the process table: on a
// loaded Mac the system now and then holds that read for seconds.
const tableWait = 500 * time.Millisecond

// A processReader reads the Engine's processes, waiting for the table at most
// wait. One read is out at a time, and all who ask meanwhile wait on it.
type processReader struct {
	read func() (spec.ProcTable, error)
	wait time.Duration
	one  singleflight.Group
}

func (r *processReader) table() (spec.ProcTable, error) {
	got := r.one.DoChan("", func() (any, error) { return r.read() })
	select {
	case res := <-got:
		if table, ok := res.Val.(spec.ProcTable); ok {
			return table, res.Err
		}
		return nil, res.Err
	case <-time.After(r.wait):
		return nil, fmt.Errorf("the system gave no process table within %s, so the processes the Engine started are not listed", r.wait)
	}
}

// processes is the Engine and each process it started (its workers and its
// web), each by RSS and by footprint, the figure each system sums; a value
// the system would not give is nil with why (R5). Without the table it is the
// Engine alone, whose footprint is read by its pid.
func (r *processReader) processes() []spec.EngineProcess {
	me := os.Getpid()
	out := []spec.EngineProcess{{Role: spec.ProcessEngine, PID: me}}
	table, err := r.table()
	if err != nil {
		out[0].Unread = []string{"rss: " + err.Error()}
	} else {
		for _, pid := range slices.Sorted(mapKeys(table)) {
			if p := table[pid]; p.PPID == me {
				out = append(out, spec.EngineProcess{Role: spec.ProcessChild, PID: pid, Name: p.Name})
			}
		}
	}
	for i := range out {
		if p, ok := table[out[i].PID]; ok && p.RSS > 0 {
			rss := p.RSS
			out[i].RSS = &rss
		} else if err == nil {
			out[i].Unread = append(out[i].Unread, "rss: the system gave none")
		}
		if fp, ferr := proc.Footprint(out[i].PID); ferr != nil {
			out[i].Unread = append(out[i].Unread, "footprint: "+ferr.Error())
		} else {
			out[i].Footprint = &fp
		}
	}
	return out
}

// mapKeys is the keys of the table, as an iterator.
func mapKeys(t spec.ProcTable) func(func(int) bool) {
	return func(yield func(int) bool) {
		for k := range t {
			if !yield(k) {
				return
			}
		}
	}
}
