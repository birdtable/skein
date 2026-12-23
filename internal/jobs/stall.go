package jobs

// A held run's progress (#396): skein job samples its command's tree once a
// minute and writes into its slot when the tree last used CPU time. A run
// whose tree uses none for its job's stall_after reads stalled: shown, and
// told to the holder's lead by the stall and wait round, never ended, since a person or the
// holder's own agent decides.

import (
	"errors"
	"strings"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// Every is how often a held run's tree is sampled: one read of the process
// table a minute.
const Every = time.Minute

// A sample is the CPU time a run's tree has used, and how many of its
// processes live.
type sample struct {
	used time.Duration
	n    int
}

// errNoTree is a sample taken before the command's tree is recorded.
var errNoTree = errors.New("the run's tree is not recorded yet")

// treeSample is what a run's tree has used, from one proc.Usage of the id
// its slot records: the command's own tree, which skein job, whose sampling
// uses CPU, is not in. false is unread, never quiet: the read failed, the
// tree is gone (proc.ErrStale), a live process's CPU time is refused
// (Unread above 0, another user's on macOS), or no process of it is listed
// while it lives (Live 0, every one hidden under Linux's hidepid).
func treeSample(u proc.TreeUsage, err error) (sample, bool) {
	if err != nil || u.Unread > 0 || u.Live == 0 {
		return sample{}, false
	}
	return sample{used: u.CPU, n: u.Live}, true
}

// progress turns samples into a slot's Progress. The first read, and any read
// whose CPU time or count of processes differs from the one before, is
// progress at its time. An unread one clears it, so the holder reads unread
// and never stalled, until a read starts it again.
type progress struct {
	last sample
	read bool
}

// next is the Progress after a sample s, read (ok) at at, where it was was.
func (p *progress) next(s sample, ok bool, at, was time.Time) time.Time {
	switch {
	case !ok:
		p.read = false
		return time.Time{}
	case !p.read || s != p.last:
		p.read, p.last = true, s
		return at
	}
	return was
}

// Watch samples the run's tree, by the id RecordTree wrote into the slot,
// at once and then every Every, through go-proc's Usage, and records its
// progress in the slot. stop ends it, and returns once the last record is
// written, so it is called before Release. A sample before the tree is
// recorded is unread.
func (h *Held) Watch() (stop func()) {
	read := func(tree string) (proc.TreeUsage, error) {
		if tree == "" {
			return proc.TreeUsage{}, errNoTree
		}
		return proc.Usage(proc.TreeID(tree))
	}
	t := time.NewTicker(Every)
	end := h.watch(read, time.Now, t.C)
	return func() { end(); t.Stop() }
}

// watch is Watch on the given reader of a tree's usage, clock and ticks.
func (h *Held) watch(read func(tree string) (proc.TreeUsage, error), now func() time.Time, tick <-chan time.Time) (stop func()) {
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var p progress
		for {
			h.sampled(&p, read, now)
			select {
			case <-quit:
				return
			case <-tick:
			}
		}
	}()
	return func() { close(quit); <-done }
}

// sampled reads one sample of the tree the slot records and records the
// progress it makes. A record that fails leaves the slot's last Progress,
// and the next sample writes again.
func (h *Held) sampled(p *progress, read func(tree string) (proc.TreeUsage, error), now func() time.Time) {
	h.mu.Lock()
	tree := h.holder.Tree
	h.mu.Unlock()
	s, ok := treeSample(read(tree))
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.s == nil {
		return
	}
	at := p.next(s, ok, now(), h.holder.Progress)
	if at.Equal(h.holder.Progress) {
		return
	}
	h.holder.Progress = at
	if h.s.Record(h.holder) != nil {
		p.read = false
	}
}

// Stalled is how long h's command has used no CPU time, and whether that is
// after or longer. A waiter, an unread holder and one no sample has read
// (Progress zero) are never stalled: unread is not quiet (#396).
func Stalled(h Holder, now time.Time, after time.Duration) (time.Duration, bool) {
	if h.Slot < 0 || h.Command == unreadCommand || h.Progress.IsZero() {
		return 0, false
	}
	quiet := now.Sub(h.Progress)
	return quiet, quiet >= after
}

// Stall is how long h may use no CPU time in q: the stall_after of the job it
// asked for, or of the queue's rule where it names none.
func (q Queue) Stall(h Holder) time.Duration {
	if mine, ok := q.all[h.Job]; ok {
		return mine.Stall()
	}
	return q.Rule.Stall()
}

// StallNote is a stalled holder of q at now as skein job lists it, "stalled
// 42m, no CPU time since 20:03Z; ", and "" for any other.
func (q Queue) StallNote(h Holder, now time.Time) string {
	quiet, stalled := Stalled(h, now, q.Stall(h))
	if !stalled {
		return ""
	}
	return "stalled " + strings.TrimSuffix(quiet.Round(time.Minute).String(), "0s") + ", no CPU time since " + clock.HM(h.Progress) + "; "
}

// StalledRuns is every run of project's agents that reads stalled at now in
// the queues of all, machine.toml's [jobs], with its slots in d's state
// folder. Slots that can't be read give none: AgentsHolding names them
// unread.
func StalledRuns(d paths.Dirs, project string, all map[string]roster.Job, now time.Time) []kspec.StalledSlot {
	out, _, _ := StalledRead(d, project, all, now)
	return out
}

// StalledRead is StalledRuns, every holder's where project is "", pid
// holders too, with the holders it could not read, which
// may be project's, are not known to stall and are never said stalled
// (#396), and why the slots themselves were not read, "" when they were.
func StalledRead(d paths.Dirs, project string, all map[string]roster.Job, now time.Time) ([]kspec.StalledSlot, []kspec.UnreadSlot, string) {
	qs, err := Queues(d, all)
	if err != nil {
		return nil, nil, err.Error()
	}
	var out []kspec.StalledSlot
	var unread []kspec.UnreadSlot
	for _, q := range qs {
		for _, h := range q.Status.Holders {
			if h.Command == unreadCommand { // whose it is is unread too, so it may be project's
				unread = append(unread, kspec.UnreadSlot{Queue: q.Name, Slot: h.Slot, Why: "its holder's note could not be read"})
				continue
			}
			if project != "" && (h.Project != project || h.Agent == "") {
				continue
			}
			if quiet, ok := Stalled(h, now, q.Stall(h)); ok {
				out = append(out, kspec.StalledSlot{Holder: h, Queue: q.Name, Quiet: quiet, Waiting: len(q.Status.Waiting), Waiters: waiters(q.Status.Waiting)})
			}
		}
	}
	return out, unread, ""
}

// StalledNow is StalledRead of every holder, machine.toml's [jobs] read at
// each call: the view's reading (#396). No machine.toml declares no slots,
// which is nothing unread; one that does not read is why the slots were not.
func StalledNow(d paths.Dirs) func(time.Time) ([]kspec.StalledSlot, []kspec.UnreadSlot, string) {
	return func(now time.Time) ([]kspec.StalledSlot, []kspec.UnreadSlot, string) {
		mf, err := machine.ConfigPath(d)
		if err != nil {
			return nil, nil, "machine.toml: " + err.Error()
		}
		c, err := rostertree.ReadMachine(mf)
		switch {
		case errors.Is(err, machine.ErrNoConfig):
			return nil, nil, ""
		case err != nil:
			return nil, nil, "machine.toml: " + err.Error()
		}
		return StalledRead(d, "", c.Jobs, now)
	}
}

// waiters are those waiting in a queue, in turn, each as Who says it.
func waiters(w []Holder) []string {
	out := make([]string, 0, len(w))
	for _, h := range w {
		out = append(out, h.Who())
	}
	return out
}
