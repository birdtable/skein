package jobs

import (
	"os"
	"sync"
	"time"

	"github.com/birdtable/go-proc/load"
	"github.com/birdtable/go-proc/proc"
)

// SampleEvery is how often a run's load and its tree's resident set are read.
const SampleEvery = 5 * time.Second

// Used is what a run used and the load it ran under, each nil where it could
// not be read (R5: unread, never 0). Cores is the machine's, 0 unread.
type Used struct {
	CPUS      *float64
	RSSPeak   *int64
	LoadMax   *float64
	LoadMean  *float64
	Cores     int
	loadSum   float64
	loadCount int
}

// Reads are the three things a sampler reads, each with whether it was read.
type Reads struct {
	Load func() (one float64, cores int, ok bool)
	RSS  func() (bytes int64, ok bool)
	CPU  func() (time.Duration, bool)
}

// MachineReads reads this machine's one-minute load, the resident sets of
// every descendant of this process (the command's tree), and the CPU time of
// the children this process has waited for since the call.
func MachineReads() Reads {
	before, beforeErr := proc.ChildrenCPU()
	return Reads{
		Load: func() (float64, int, bool) {
			r, err := load.Read()
			return r.One, r.CPUs, err == nil
		},
		RSS: func() (int64, bool) { return descendantsResident(os.Getpid()) }, //nolint:forbidigo // the run's own pid, as Holder's PID is
		CPU: func() (time.Duration, bool) {
			now, err := proc.ChildrenCPU()
			if err != nil || beforeErr != nil || now < before {
				return 0, false
			}
			return now - before, true
		},
	}
}

// descendantsResident is the sum of the resident sets of every process below
// this one, from one read of the process table; unread when any is refused.
func descendantsResident(self int) (int64, bool) {
	table, err := proc.Table()
	if err != nil {
		return 0, false
	}
	below := map[int]bool{self: true}
	for grew := true; grew; {
		grew = false
		for pid, p := range table {
			if !below[pid] && below[p.PPID] {
				below[pid], grew = true, true
			}
		}
	}
	var sum int64
	for pid := range below {
		if pid == self {
			continue
		}
		p := table[pid]
		if !p.ResidentRead {
			return 0, false
		}
		sum += p.Resident
	}
	return sum, true
}

// Sample reads r at once and every each until the returned stop is called,
// which returns what was used. Reads that fail leave their figure nil.
func Sample(r Reads, each time.Duration) (stop func() Used) {
	var (
		mu   sync.Mutex
		u    Used
		quit = make(chan struct{})
		done = make(chan struct{})
	)
	take := func() {
		mu.Lock()
		defer mu.Unlock()
		if r.Load != nil {
			if one, cores, ok := r.Load(); ok {
				u.Cores = cores
				if u.LoadMax == nil || one > *u.LoadMax {
					m := one
					u.LoadMax = &m
				}
				u.loadSum += one
				u.loadCount++
			}
		}
		if r.RSS != nil {
			if b, ok := r.RSS(); ok && (u.RSSPeak == nil || b > *u.RSSPeak) {
				u.RSSPeak = &b
			}
		}
	}
	go func() {
		defer close(done)
		t := time.NewTicker(each)
		defer t.Stop()
		for {
			take()
			select {
			case <-quit:
				return
			case <-t.C:
			}
		}
	}()
	return func() Used {
		close(quit)
		<-done
		mu.Lock()
		defer mu.Unlock()
		take1 := u
		if u.loadCount > 0 {
			m := u.loadSum / float64(u.loadCount)
			take1.LoadMean = &m
		}
		if r.CPU != nil {
			if d, ok := r.CPU(); ok {
				s := d.Seconds()
				take1.CPUS = &s
			}
		}
		return take1
	}
}
