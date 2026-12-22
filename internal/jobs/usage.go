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
		RSS: func() (int64, bool) { return descendantsResident(os.Getpid()) },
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
	var sum int64
	for pid := range treeBelow(table, self) {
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

// treeBelow is self and every process below it in table. A parent younger
// than its child is none: Windows keeps the pid of a parent that ended and
// gives it out again, so it names a stranger.
func treeBelow(table map[int]proc.Proc, self int) map[int]bool {
	below := map[int]bool{self: true}
	for grew := true; grew; {
		grew = false
		for pid, p := range table {
			if below[pid] || !below[p.PPID] || table[p.PPID].Born.Time().After(p.Born.Time()) {
				continue
			}
			below[pid], grew = true, true
		}
	}
	return below
}

// sampler is what Sample has read so far.
type sampler struct {
	mu sync.Mutex
	r  Reads
	u  Used
}

// take reads each figure once and keeps the largest, and the load for the mean.
func (s *sampler) take() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.r.Load != nil {
		if one, cores, ok := s.r.Load(); ok {
			s.u.Cores = cores
			if s.u.LoadMax == nil || one > *s.u.LoadMax {
				s.u.LoadMax = &one
			}
			s.u.loadSum += one
			s.u.loadCount++
		}
	}
	if s.r.RSS != nil {
		if b, ok := s.r.RSS(); ok && (s.u.RSSPeak == nil || b > *s.u.RSSPeak) {
			s.u.RSSPeak = &b
		}
	}
}

// used is what was read, with the mean load and the CPU time now.
func (s *sampler) used() Used {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.u
	if u.loadCount > 0 {
		m := u.loadSum / float64(u.loadCount)
		u.LoadMean = &m
	}
	if s.r.CPU != nil {
		if d, ok := s.r.CPU(); ok {
			secs := d.Seconds()
			u.CPUS = &secs
		}
	}
	return u
}

// Sample reads r at once and every each until the returned stop is called,
// which returns what was used. Reads that fail leave their figure nil.
func Sample(r Reads, each time.Duration) (stop func() Used) {
	s := &sampler{r: r}
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(each)
		defer t.Stop()
		for {
			s.take()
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
		return s.used()
	}
}
