package ledger

// What a round's readers ask of the ledger, kept per agent and fed only
// the lines past where it stopped: each walk in read.go read the whole
// chain again, per agent, every round, and a round's cost grew with the
// fleet's history. A chain that is not the one the index saw, a restored
// database or another machine's, and a worker's first read, are replayed
// once, beside the round: until the replay ends the round reads by the
// walks, which answer the same.

import (
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// folds is one agent's answer to each reader, as its lines so far leave
// it: each field is the walk of read.go it stands for, line by line.
type folds struct {
	closed          bool        // ClosedSince
	lastRan         time.Time   // LastRan
	unended         []time.Time // Unended
	relinked        string      // LastRelinked
	asked, finished bool        // Ending, before its last word
	fresh           bool        // FreshAsked
	account         string      // AccountAsked
	queued          bool        // QueuedSince: whether it waits,
	queuedAt        time.Time   // and since when
	ran, clean      spec.Tri    // Ended
	lastStart       time.Time   // statusread's LastStart
	reason          string      // the reason of its last queued, refused or blocked line, a refusal's marked,
	hasReason       bool        // since its last start or resume (Apply's deps)
}

func newFolds() *folds { return &folds{ran: spec.No, clean: spec.Unread} }

// add is f with l, one of its agent's lines, read.
func (f *folds) add(l Line) {
	start := l.Action == Started || l.Action == Resumed || l.Action == Adopted
	f.runs(l, start)
	f.holds(l)
	if l.Action == Started || l.Action == Resumed || l.Action == Expired {
		f.queued = false
	}
	if l.Action == Started || l.Action == Resumed {
		f.hasReason = false
	}
}

// runs is f with l read for its runs: how the last began and ended, and
// what was asked of it since.
func (f *folds) runs(l Line, start bool) {
	if l.Action != spec.LedgerDecision {
		f.closed = l.Action == Closed
		if l.Action != Relinked {
			f.lastRan = time.Time{}
			if start {
				f.lastRan = l.At
			}
		}
	}
	switch {
	case start:
		f.unended = append(f.unended, l.At)
		f.relinked, f.asked, f.finished, f.fresh, f.account = "", false, false, false, ""
		f.ran, f.clean, f.lastStart = spec.Yes, spec.No, l.At
	case l.Action == Closed || l.Action == Parked || l.Action == Requested || l.Action == Expired:
		f.unended = nil
	}
	if (l.Action == Closed || l.Action == Parked) && f.ran == spec.Yes {
		f.clean = spec.Yes
	}
}

// holds is f with l read for what stands of its asks: a stand-down or a
// park asked, an exit, a queued start and how it was asked for.
func (f *folds) holds(l Line) {
	switch l.Action {
	case Relinked:
		f.relinked = l.Account
	case Requested, Parked:
		f.asked = true
	case Closed:
		if l.Exit != nil && *l.Exit == 0 {
			f.finished = true
		}
	case Queued:
		f.fresh = f.fresh || l.Fresh
		if l.Account != "" {
			f.account = l.Account
		}
		if !f.queued {
			f.queued, f.queuedAt = true, l.At
		}
		f.reason, f.hasReason = l.Reason, true
	case Refused, Blocked:
		f.reason, f.hasReason = spec.LedgerRefusalMark+l.Reason, true
	case Expired:
		f.fresh, f.account = false, ""
	}
}

// at is where a fold stands in a chain: how many lines it read, and the
// last of them, by what tells one chain's line from another's.
type at struct {
	n    int
	seq  int64
	hash string
	when time.Time
	act  string
	who  string
}

// same is whether a and b are one place in one chain.
func (a at) same(b at) bool {
	return a.n == b.n && a.seq == b.seq && a.hash == b.hash && a.when.Equal(b.when) && a.act == b.act && a.who == b.who
}

func atEnd(lines []Line) at {
	if len(lines) == 0 {
		return at{}
	}
	l := lines[len(lines)-1]
	return at{n: len(lines), seq: l.Seq, hash: l.Hash, when: l.At, act: l.Action, who: l.Agent}
}

// An Index is one fleet's ledger as its round's readers ask it, kept
// between rounds in the process that reads it.
type Index struct {
	mu        sync.Mutex
	at        at
	agents    map[string]*folds
	replaying bool
	replayed  chan struct{} // closed when a replay ends, nil while none ran
	read      int64         // lines read into the index since it was made
}

// indexes is each fleet's Index in this process, by state folder and fleet.
var indexes sync.Map //nolint:gochecknoglobals // a process's own place in each fleet's ledger, as Engine.held is

// IndexOf is the Index of project's ledger under d in this process.
func IndexOf(d paths.Dirs, project string) *Index {
	ix, _ := indexes.LoadOrStore([2]string{d.State, project}, &Index{agents: map[string]*folds{}})
	return ix.(*Index) //nolint:forcetypeassert,errcheck // the map holds only these
}

// Feed brings the index to lines, a whole chain of the fleet, reading only
// the lines past where it stopped, and says whether it answers for lines.
// A chain whose line where it stopped is not the one it read, or shorter,
// is another chain: it is replayed beside the caller, which reads by the
// walks until the replay ends, and so is the first chain fed.
func (x *Index) Feed(lines []Line) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.at.n > 0 && x.at.n <= len(lines) && atEnd(lines[:x.at.n]).same(x.at) {
		x.read += addAll(x.agents, lines[x.at.n:])
		x.at = atEnd(lines)
		return true
	}
	if len(lines) == 0 {
		x.agents, x.at = map[string]*folds{}, at{}
		return true
	}
	if !x.replaying {
		x.replaying, x.replayed = true, make(chan struct{})
		go x.replay(slices.Clip(lines))
	}
	return false
}

// placed is how many lines the index has read of the chain it answers
// for, where it has read some and replays none: a read past its last line
// (FeedPast) brings it on.
func (x *Index) placed() (int, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.at.n, x.at.n > 0 && !x.replaying
}

// FeedPast brings the index on by tail, the chain's lines from the last one
// it read, total in all, reading only those past it, and says whether it
// answers for the chain: false where tail does not start with that line, or
// total does not follow from it, which is another chain for Feed.
func (x *Index) FeedPast(tail []Line, total int) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.replaying || x.at.n == 0 || len(tail) == 0 || total != x.at.n-1+len(tail) {
		return false
	}
	first := atEnd(tail[:1])
	first.n = x.at.n
	if !first.same(x.at) {
		return false
	}
	x.read += addAll(x.agents, tail[1:])
	x.at = atEnd(tail)
	x.at.n = total
	return true
}

// replay reads lines, a chain from its start, into folds of its own, and
// makes them the index's: a later Feed reads on from them.
func (x *Index) replay(lines []Line) {
	agents := map[string]*folds{}
	n := addAll(agents, lines)
	x.mu.Lock()
	defer x.mu.Unlock()
	x.agents, x.at, x.replaying = agents, atEnd(lines), false
	x.read += n
	close(x.replayed)
}

// addAll reads lines into agents, and is how many it read.
func addAll(agents map[string]*folds, lines []Line) int64 {
	for _, l := range lines {
		f := agents[l.Agent]
		if f == nil {
			f = newFolds()
			agents[l.Agent] = f
		}
		f.add(l)
	}
	return int64(len(lines))
}

// Replayed is closed once the replay running ends; nil where none ran.
func (x *Index) Replayed() <-chan struct{} {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.replayed
}

// Read is how many lines the index has read since it was made: a round
// that reads only what is new adds only those.
func (x *Index) Read() int64 {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.read
}

// of is agent's folds, an agent with no line's where it has none.
func (x *Index) of(agent string) folds {
	x.mu.Lock()
	defer x.mu.Unlock()
	if f := x.agents[agent]; f != nil {
		return *f
	}
	return *newFolds()
}

// ClosedSince is ClosedSince of the lines fed.
func (x *Index) ClosedSince(agent string) bool { return x.of(agent).closed }

// FreshAsked is FreshAsked of the lines fed.
func (x *Index) FreshAsked(agent string) bool { return x.of(agent).fresh }

// AccountAsked is AccountAsked of the lines fed.
func (x *Index) AccountAsked(agent string) string { return x.of(agent).account }

// Ending is Ending of the lines fed.
func (x *Index) Ending(agent string) (asked, finished bool) {
	f := x.of(agent)
	return f.asked, f.finished && !f.asked
}

// RunsOf is RunsOf of the lines fed, its Unended a slice of its own.
func (x *Index) RunsOf(agent string) Runs {
	f := x.of(agent)
	return Runs{Last: f.lastRan, Unended: slices.Clone(f.unended), Relinked: f.relinked}
}

// Ended is Ended of the lines fed.
func (x *Index) Ended(agent string) (ran, clean spec.Tri) {
	f := x.of(agent)
	return f.ran, f.clean
}

// LastStart is when the lines fed last started, resumed or adopted agent.
func (x *Index) LastStart(agent string) time.Time { return x.of(agent).lastStart }

// QueuedSince is QueuedSince of the lines fed, a map of its own.
func (x *Index) QueuedSince() map[string]time.Time {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]time.Time{}
	for a, f := range x.agents {
		if f.queued {
			out[a] = f.queuedAt
		}
	}
	return out
}

// LastQueued is each agent's last queued reason since its last start or
// resume, a refusal's marked (spec.LedgerRefusalMark), a map of its own
// the caller may change: what LastQueued of the lines gives.
func (x *Index) LastQueued() map[string]string {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]string{}
	for a, f := range x.agents {
		if f.hasReason {
			out[a] = f.reason
		}
	}
	return out
}

// LastQueued is each agent's last held reason in lines since its last
// start or resume: a queued line's reason, or a refused or blocked line's
// marked with spec.LedgerRefusalMark. A round holds a start to it, so a
// start refused or queued for one reason writes its line once, and a new
// reason writes a new one. The Index answers the same.
func LastQueued(lines []Line) map[string]string {
	last := map[string]string{}
	for _, l := range lines {
		switch l.Action {
		case Queued:
			last[l.Agent] = l.Reason
		case Refused, Blocked:
			last[l.Agent] = spec.LedgerRefusalMark + l.Reason
		case Started, Resumed:
			delete(last, l.Agent)
		}
	}
	return last
}
