package engine

// What a loop's round cost: read at its start and at its end, and at each
// step between, with no timer of its own, and kept for the Engine's own run,
// so skein engine --json shows a loop's last rounds. A command the loop
// serves is measured the same way and
// kept apart, so its cost is its own and not a round's.

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// RoundsKept is how many of its last rounds a worker keeps and tells, and
// how many of the commands it served.
const RoundsKept = 20

// whyKept is how much of a round's trigger it keeps, in bytes, so the rounds
// a worker tells stay far inside what the Engine's door reads.
const whyKept = 120

// Asked is what this process has asked of the ledger so far: its asks of
// the Engine and the lines they handed back.
type Asked struct{ Asks, Lines int64 }

// Rounds keeps a worker's last rounds' cost. CPU reads the process's own
// CPU time, nil where the build reads none; Asked reads what it asked of
// the ledger, nil for none; Database is what was asked of the fleet's and
// the machine's databases so far, by message, nil for none; Now is the clock. Its zero value, with Now set,
// measures all but the CPU and the asks. A nil *Rounds measures nothing.
type Rounds struct {
	CPU   func() (time.Duration, error)
	Asked func() Asked
	Now   func() time.Time

	Database func() map[string]int64

	mu     sync.Mutex
	kept   []spec.EngineRound
	served []spec.EngineRound
	audit  *spec.EngineAudit
}

// Audit keeps what the worker's audits have found so far, told with its
// rounds.
func (r *Rounds) Audit(found *spec.EngineAudit) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.audit = found
}

// Audited is what Audit last kept, nil for none.
func (r *Rounds) Audited() *spec.EngineAudit {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.audit
}

// Round is one round being measured, from Start to End: nil measures
// nothing.
type Round struct {
	of      *Rounds
	why     string
	start   time.Time
	spent   runcost.Spent
	asked   Asked
	base    map[string]int64 // Database's as the round began
	step    string
	stepAt  time.Time
	forked  int64 // the process's children when the step began
	steps   []spec.EngineRoundStep
	stepped map[string]int
	command bool // a command served, kept among the served, not the rounds
	// failed is why the round failed (Fail); a served command keeps it empty
	failed string
	waits  string // Waits
}

// Start begins measuring a round run for why.
func (r *Rounds) Start(why string) *Round {
	if r == nil {
		return nil
	}
	if len(why) > whyKept {
		why = strings.ToValidUTF8(why[:whyKept], "")
	}
	now := r.Now()
	return &Round{of: r, why: why, start: now, spent: runcost.Read(r.CPU), asked: r.asked(), base: r.database(), stepAt: now, stepped: map[string]int{}}
}

// Serve begins measuring a command the worker serves, named as its Command
// names it: its End keeps it among the commands served (Served), apart from
// the rounds. The counts are the process's, as a round's are, so a round
// running beside it counts in both.
func (r *Rounds) Serve(command string) *Round {
	rd := r.Start(command)
	if rd != nil {
		rd.command = true
	}
	return rd
}

// Step ends the step running, if any, and begins the one named: a name the
// round ran before adds to its time.
func (rd *Round) Step(name string) {
	if rd == nil {
		return
	}
	now := rd.of.Now()
	rd.endStep(now)
	rd.step, rd.stepAt, rd.forked = name, now, runcost.Children()
}

// Fail marks the round failed by err, kept to whyKept bytes; a nil err
// marks nothing.
func (rd *Round) Fail(err error) {
	if rd == nil || err == nil {
		return
	}
	rd.failed = err.Error()
	if len(rd.failed) > whyKept {
		rd.failed = strings.ToValidUTF8(rd.failed[:whyKept], "")
	}
}

// Waits says what a later round would do by itself, "" for nothing.
func (rd *Round) Waits(what string) {
	if rd == nil {
		return
	}
	if len(what) > whyKept {
		what = strings.ToValidUTF8(what[:whyKept], "")
	}
	rd.waits = what
}

// EndIn is End for a round of ctx's step (kernel/step), and keeps nothing once
// that step was left behind: a round that wakes late is none of the fleet's,
// whose next loop keeps its rounds in the same place.
func (rd *Round) EndIn(ctx context.Context) {
	_ = step.Act(ctx, func(context.Context) error { rd.End(); return nil }) //nolint:errcheck // refused is the case: there is nothing to keep
}

// End ends the round and its step, and keeps it among the last RoundsKept.
func (rd *Round) End() {
	if rd == nil {
		return
	}
	r := rd.of
	now := r.Now()
	rd.endStep(now)
	spent, asked := runcost.Read(r.CPU).Since(rd.spent), r.asked()
	out := spec.EngineRound{At: now.UTC(), Why: rd.why, WallMS: ms(now.Sub(rd.start)), AllocBytes: spent.AllocBytes, GCCPUMS: ms(spent.GCCPU),
		Steps: rd.steps, LedgerAsks: asked.Asks - rd.asked.Asks, LedgerLines: asked.Lines - rd.asked.Lines, Failed: rd.failed, Waits: rd.waits, Children: spent.Children, Starts: spent.Starts, Database: since(rd.base, r.database())}
	if spent.CPUErr != nil {
		out.Unread = append(out.Unread, "cpu: "+spent.CPUErr.Error())
	} else {
		cpu := ms(spent.CPU)
		out.CPUMS = &cpu
	}
	if out.Steps == nil {
		out.Steps = []spec.EngineRoundStep{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	into := &r.kept
	if rd.command {
		into = &r.served
	}
	*into = append(*into, out)
	if len(*into) > RoundsKept {
		*into = append((*into)[:0:0], (*into)[len(*into)-RoundsKept:]...)
	}
}

// Last is the rounds kept, oldest first, a copy of its own.
func (r *Rounds) Last() []spec.EngineRound {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]spec.EngineRound(nil), r.kept...)
}

// Served is the commands served kept, oldest first, a copy of its own.
func (r *Rounds) Served() []spec.EngineRound {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]spec.EngineRound(nil), r.served...)
}

// endStep adds the step running, if any, its time to now and the
// processes it started.
func (rd *Round) endStep(now time.Time) {
	if rd.step == "" {
		return
	}
	took, forked := ms(now.Sub(rd.stepAt)), runcost.Children()-rd.forked
	if i, ok := rd.stepped[rd.step]; ok {
		rd.steps[i].MS += took
		rd.steps[i].Children += forked
	} else {
		rd.stepped[rd.step] = len(rd.steps)
		rd.steps = append(rd.steps, spec.EngineRoundStep{Step: rd.step, MS: took, Children: forked})
	}
	rd.step = ""
}

// asked is what the process has asked of the ledger so far, nothing where
// no reader is set.
func (r *Rounds) asked() Asked {
	if r.Asked == nil {
		return Asked{}
	}
	return r.Asked()
}

// database is what was asked of the databases so far, nothing where no
// reader is set.
func (r *Rounds) database() map[string]int64 {
	if r.Database == nil {
		return nil
	}
	return r.Database()
}

// since is what now counts over base, by name, nil where nothing does.
func since(base, now map[string]int64) map[string]int64 {
	var out map[string]int64
	for name, n := range now {
		if n -= base[name]; n > 0 {
			if out == nil {
				out = map[string]int64{}
			}
			out[name] = n
		}
	}
	return out
}

// ms is d in milliseconds.
func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
