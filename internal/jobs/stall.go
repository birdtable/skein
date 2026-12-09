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

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// Every is how often a held run's tree is sampled: one read of the process
// table a minute.
const Every = time.Minute

// A sample is the CPU time a run's tree has used, and how many processes it
// holds.
type sample struct {
	used time.Duration
	n    int
}

// treeSample is what the tree below root has used, from one read of the
// table. root, skein job itself, is left out: its own sampling uses CPU.
// false is unread: root is not in the table, or a process's CPU time is
// unread, which is not 0.
func treeSample(t kspec.ProcTable, root int) (sample, bool) {
	tree := t.Tree(root)
	if len(tree) == 0 {
		return sample{}, false
	}
	var s sample
	for _, p := range tree[1:] {
		if !p.UsedRead {
			return sample{}, false
		}
		s.used += p.Used
		s.n++
	}
	return s, true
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

// Watch samples the tree below root, this process, at once and then every
// Every, through the build's process table, and records its progress in the
// slot. stop ends it, and returns once the last record is written, so it is
// called before Release. With no table wired every sample is unread.
func (h *Held) Watch(root int) (stop func()) {
	procs, err := kspec.WiredProcesses()
	read := func() (kspec.ProcTable, error) {
		if err != nil {
			return nil, err
		}
		return procs.ReadTable()
	}
	t := time.NewTicker(Every)
	end := h.watch(root, read, time.Now, t.C)
	return func() { end(); t.Stop() }
}

// watch is Watch on the given table, clock and ticks.
func (h *Held) watch(root int, read func() (kspec.ProcTable, error), now func() time.Time, tick <-chan time.Time) (stop func()) {
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var p progress
		for {
			h.sampled(&p, root, read, now)
			select {
			case <-quit:
				return
			case <-tick:
			}
		}
	}()
	return func() { close(quit); <-done }
}

// sampled reads one sample and records the progress it makes. A record that
// fails leaves the slot's last Progress, and the next sample writes again.
func (h *Held) sampled(p *progress, root int, read func() (kspec.ProcTable, error), now func() time.Time) {
	var s sample
	ok := false
	if t, err := read(); err == nil {
		s, ok = treeSample(t, root)
	}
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
func StalledRuns(d paths.Dirs, project string, all map[string]machine.Job, now time.Time) []kspec.StalledSlot {
	out, _, _ := StalledRead(d, project, all, now)
	return out
}

// StalledRead is StalledRuns, every holder's where project is "", pid
// holders too, with the holders it could not read, which
// may be project's, are not known to stall and are never said stalled
// (#396), and why the slots themselves were not read, "" when they were.
func StalledRead(d paths.Dirs, project string, all map[string]machine.Job, now time.Time) ([]kspec.StalledSlot, []kspec.UnreadSlot, string) {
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
		c, err := machine.ReadConfig(mf)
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
