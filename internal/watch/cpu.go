package watch

// A seat's CPU use outside a `skein job`: the Engine's watch reads each
// running agent's process tree every round, keeps what each seat used as a
// count of CPU seconds, and tells a lead once when a seat's processes outside
// any job use more than a limit's cores for the limit's minutes in a row.

import (
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/formation"
)

// CPUOutsideJob is the kind of a finding that a seat's processes outside a
// `skein job` used more cores than [watch] cpu_outside_job allows.
const CPUOutsideJob = "cpu outside a job"

// A CPULimit is [watch] cpu_outside_job: more than Cores cores for Minutes
// minutes.
type CPULimit struct {
	Cores   float64
	Minutes int
}

// A SeatProc is one process of a seat's tree as one round read it.
type SeatProc struct {
	PID   int
	Start string
	Name  string // the program's base name, never its arguments
	Used  time.Duration
	// UsedRead is whether the system gave Used; an unread one is not 0.
	UsedRead bool
	// InJob is whether a `skein job` holds it (it is below a holder's pid).
	InJob bool
}

// A Seat is a running agent and its tree, one round's read. Unread says why
// the tree, or the jobs that hold part of it, could not be read.
type Seat struct {
	Agent  string
	Procs  []SeatProc
	Unread string
}

// Spent is the CPU seconds a seat used since the last Take, all of its
// processes and those outside a job.
type Spent struct{ Total, Outside float64 }

type procKey struct {
	pid   int
	start string
}

type seatState struct {
	procs   map[procKey]time.Duration
	spent   Spent
	outside float64 // CPU seconds outside a job since the first read
	base    float64 // outside when the stretch over the limit began
	last    time.Time
	since   time.Time // the episode's start, zero when none
	top     string
	unread  bool
}

// CPUWatch keeps what each seat used between rounds. A seat's first read
// only baselines: a process that ran before skein looked is never
// counted as used in this round. The zero value is ready.
type CPUWatch struct {
	seats map[string]*seatState
}

// Observe reads this round's seats at now and returns the findings for those
// whose outside-job CPU stayed over limit for its minutes: one a seat, its
// Since the start of the stretch, so the notices tell it once an episode. A
// seat whose read is unread is told of no stretch and ends none: unread is
// not low. lead says who each finding is told to, as the roster has it, and
// ok false for a seat the roster does not name. A zero limit tells nothing,
// and the spent seconds are still kept.
func (w *CPUWatch) Observe(now time.Time, seats []Seat, limit CPULimit, lead func(agent string) (name, lead string, operator, ok bool)) []Finding {
	if w.seats == nil {
		w.seats = map[string]*seatState{}
	}
	live := map[string]bool{}
	var out []Finding
	for _, s := range seats {
		live[s.Agent] = true
		st := w.seats[s.Agent]
		first := st == nil
		if first {
			st = &seatState{procs: map[procKey]time.Duration{}}
			w.seats[s.Agent] = st
		}
		st.unread = s.Unread != "" || slices.ContainsFunc(s.Procs, func(p SeatProc) bool { return !p.UsedRead })
		if st.unread {
			st.last = time.Time{} // the gap is not a rate
			continue
		}
		var total, outside, top float64
		seen := map[procKey]time.Duration{}
		for _, p := range s.Procs {
			k := procKey{p.PID, p.Start}
			seen[k] = p.Used
			prev, known := st.procs[k]
			d := p.Used - prev
			if !known {
				if first || st.last.IsZero() {
					continue // read before skein looked
				}
				d = p.Used
			}
			if d <= 0 {
				continue
			}
			total += d.Seconds()
			if !p.InJob {
				outside += d.Seconds()
				if d.Seconds() > top {
					top = d.Seconds()
					st.top = fmt.Sprintf("%s (pid %d)", p.Name, p.PID)
				}
			}
		}
		st.procs = seen
		st.spent.Total += total
		st.spent.Outside += outside
		if !st.last.IsZero() && now.After(st.last) {
			st.outside += outside
			rate := outside / now.Sub(st.last).Seconds()
			switch {
			case rate <= limit.Cores:
				st.since = time.Time{}
			case st.since.IsZero():
				st.since, st.base = st.last, st.outside-outside
			}
			if !st.since.IsZero() {
				span := now.Sub(st.since)
				used := (st.outside - st.base) / span.Seconds()
				if limit.Cores > 0 && limit.Minutes > 0 && span >= time.Duration(limit.Minutes)*time.Minute {
					if name, ld, op, ok := lead(s.Agent); ok {
						out = append(out, Finding{
							Agent: name, Kind: CPUOutsideJob, Since: st.since, Lead: ld, Operator: op,
							Detail: fmt.Sprintf("its processes outside a skein job used %.1f cores for %d minutes, most by %s: a heavy run belongs in skein job, so it waits its turn", used, int(span.Minutes()), st.top),
						})
					}
				}
			}
		}
		st.last = now
	}
	for name := range w.seats {
		if !live[name] {
			delete(w.seats, name) // a stopped seat's processes are not its next run's
		}
	}
	return out
}

// Take is what each seat used since the last Take, by agent, and starts
// the count again. A seat that was never read has none.
func (w *CPUWatch) Take() map[string]Spent {
	out := map[string]Spent{}
	for name, st := range w.seats {
		if st.spent != (Spent{}) {
			out[name] = st.spent
			st.spent = Spent{}
		}
	}
	return out
}

// LeadOf is the lead each finding is told to, from the roster's agent lookup:
// the agent's parent, the operator where that is who it reports to, and ok
// false for a name the roster does not hold.
func LeadOf(agent func(name string) (formation.Agent, bool)) func(string) (string, string, bool, bool) {
	return func(name string) (string, string, bool, bool) {
		a, ok := agent(name)
		if !ok {
			return "", "", false, false
		}
		if lead := a.Parent(); lead != formation.Operator {
			return a.Name, lead, false, true
		}
		return a.Name, "", true, true
	}
}
