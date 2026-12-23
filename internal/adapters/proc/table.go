package proc

// The whole process table in one read, for the view: each
// process's parent, resident memory, CPU and start, so an agent's tree is a
// walk over one sample and not a program per pid. Its name only, never its
// arguments, which is where secrets travel.

import (
	"strings"
	"time"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Proc and Table are the slot's (spec.Processes), under the names this
// package has always given them.
type (
	// Proc is spec.Proc.
	Proc = spec.Proc
	// Table is spec.ProcTable.
	Table = spec.ProcTable
)

// ReadTable reads the table through go-proc, in one sample and by no
// program run.
func ReadTable() (Table, error) {
	procs, err := goproc.Table()
	if err != nil {
		return nil, err
	}
	return tableOf(procs, time.Now()), nil
}

// tableOf is go-proc's sample as the slot's table, read at now: the start as
// a record writes it (FormatStart), the CPU time used, and CPU as the
// process's average over its life, as ps's is. A resident size or CPU time the system would not give is
// 0 here, which spec.Proc can't tell from an idle process. A process whose
// parent's pid names a younger one has no parent, 0: Windows keeps the pid of
// a parent that ended and gives it out again, so it names a stranger.
func tableOf(procs map[int]goproc.Proc, now time.Time) Table {
	t := make(Table, len(procs))
	for pid, g := range procs {
		p := Proc{PID: pid, PPID: g.PPID, Name: g.Name, Start: FormatStart(g.Born), Born: g.Born.Time()}
		if par, ok := procs[g.PPID]; ok && par.Born.Time().After(g.Born.Time()) && !g.Born.Time().IsZero() {
			p.PPID = 0
		}
		if g.ResidentRead {
			p.RSS = g.Resident
		}
		if g.CPURead {
			p.Used, p.UsedRead = g.CPU, true
		}
		if born := g.Born.Time(); g.CPURead && !born.IsZero() {
			if life := now.Sub(born); life > 0 {
				p.CPU = 100 * g.CPU.Seconds() / life.Seconds()
			}
		}
		t[pid] = p
	}
	return t
}

// When is a Start as a time: lstart, in UTC as FormatStart writes it. Linux's clock ticks are not a time without the boot's, and say
// false, as anything else does that does not parse.
func When(start string) (time.Time, bool) {
	t, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(strings.Fields(start), " "), time.UTC)
	return t, err == nil
}
