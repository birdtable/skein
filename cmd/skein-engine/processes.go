package main

import (
	"os"
	"slices"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// processes is the Engine and each process it started (its workers and its
// web), each by RSS and by footprint, the figure each system sums; a value
// the system would not give is nil with why (R5).
func processes() []spec.EngineProcess {
	me := os.Getpid()
	out := []spec.EngineProcess{{Role: spec.ProcessEngine, PID: me}}
	table, err := proc.ReadTable()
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
