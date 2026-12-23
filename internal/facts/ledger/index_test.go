package ledger

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// chainOf is n lines of agents' actions, drawn from seed, each with its
// place in a chain named chain.
func chainOf(n int, seed uint64, chain string) []Line {
	r := rand.New(rand.NewPCG(seed, seed)) //nolint:gosec // a test's lines, not a secret
	agents := []string{"hub", "builder-1", "builder-2", "fixer", ""}
	actions := []string{Started, Resumed, Adopted, Queued, Refused, Blocked, Closed, Parked, Requested, Expired, Relinked, Unlinked, spec.LedgerDecision, Watch, Sent, spec.LedgerOutOfChain, NoteLeft, Dropped, WithYou,
		spec.LedgerBudgetWarned, spec.LedgerProbeFailed, spec.LedgerProbeUnread, Missed, JobTaken}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	out := make([]Line, n)
	for i := range out {
		l := Line{Seq: int64(i + 1), Hash: fmt.Sprintf("%s%d", chain, i+1), At: at.Add(time.Duration(i) * time.Minute),
			Agent: agents[r.IntN(len(agents))], Action: actions[r.IntN(len(actions))], Reason: fmt.Sprintf("why %d", r.IntN(4))}
		switch l.Action {
		case Queued:
			l.Fresh = r.IntN(3) == 0
			if r.IntN(2) == 0 {
				l.Account = fmt.Sprintf("acct-%d", r.IntN(3))
			}
		case Closed:
			if c := r.IntN(3); c < 2 {
				l.Exit = &c
			}
		case Relinked, Unlinked, Started, Resumed:
			l.Account = fmt.Sprintf("acct-%d", r.IntN(3))
		case JobTaken: // it names who took the slot, and no agent
			l.Agent, l.By = "", l.Agent
		}
		out[i] = l
	}
	return out
}

// answersAsWalks fails where x answers any agent otherwise than the walks
// of read.go answer lines.
func answersAsWalks(t *testing.T, x *Index, lines []Line, when string) {
	t.Helper()
	for _, a := range []string{"hub", "builder-1", "builder-2", "fixer", "", "never"} {
		ran, clean := Ended(lines, a)
		xran, xclean := x.Ended(a)
		asked, fin := Ending(lines, a)
		xasked, xfin := x.Ending(a)
		got := fmt.Sprint(x.ClosedSince(a), x.FreshAsked(a), x.AccountAsked(a), xasked, xfin, x.RunsOf(a), xran, xclean, x.LastStart(a), x.JobEnded(a))
		want := fmt.Sprint(ClosedSince(lines, a), FreshAsked(lines, a), AccountAsked(lines, a), asked, fin, RunsOf(lines, a), ran, clean, lastStart(lines, a), JobEnded(lines, a))
		if got != want {
			t.Fatalf("%s, %q: the index answers\n %s\nthe walks\n %s", when, a, got, want)
		}
	}
	if got, want := x.QueuedSince(), QueuedSince(lines); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s: queued since %v, the walk %v", when, got, want)
	}
	if got, want := x.LastQueued(), LastQueued(lines); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s: last queued %v, the walk %v", when, got, want)
	}
	for _, a := range []string{"hub", "builder-1", "builder-2", "fixer", "", "never"} {
		reason, holds := x.Holding(a)
		hold, wants := Holding(lines, a)
		if holds != wants || reason != hold.Reason {
			t.Fatalf("%s, %q: the index holds %v (%q), the walk %v (%q)", when, a, holds, reason, wants, hold.Reason)
		}
	}
}

// lastStart is the walk of statusread's LastStart, which the index stands
// for.
func lastStart(lines []Line, agent string) time.Time {
	var at time.Time
	for _, l := range lines {
		if l.Agent == agent && (l.Action == Started || l.Action == Resumed || l.Action == Adopted) {
			at = l.At
		}
	}
	return at
}

// fed is x fed lines, its first chain replayed to the end.
func fed(t *testing.T, x *Index, lines []Line) {
	t.Helper()
	if !x.Feed(lines) {
		<-x.Replayed()
		if !x.Feed(lines) {
			t.Fatal("the index does not answer once its replay ended")
		}
	}
}

// The index answers every reader of a round as the walk over the whole
// chain does, fed the chain a few lines at a time, whatever the lines.
//
// What it costs when this fails: a round reading the index starts, holds or
// resumes an agent otherwise than one reading every line would.
func TestTheIndexAnswersAsTheWalksDo(t *testing.T) {
	t.Parallel()
	for seed := range uint64(5) {
		lines := chainOf(3_000, seed, "a")
		x := &Index{agents: map[string]*folds{}}
		r := rand.New(rand.NewPCG(seed, 7)) //nolint:gosec // a test's cut points
		for k := 1 + r.IntN(40); ; k = min(k+1+r.IntN(40), len(lines)) {
			fed(t, x, lines[:k])
			answersAsWalks(t, x, lines[:k], fmt.Sprintf("seed %d, %d lines", seed, k))
			if k == len(lines) {
				break
			}
		}
	}
}

// A chain that is not the one the index read, as after a restore, is
// replayed once, beside the round: until it is, the index says it does not
// answer, so the round reads by the walks; after, it answers for the new
// chain and reads only its new lines.
//
// What it costs when this fails: a restored ledger is answered from the
// old chain, or every round replays the whole chain again.
func TestAnotherChainIsReplayedOnceBesideTheRound(t *testing.T) {
	t.Parallel()
	x := &Index{agents: map[string]*folds{}}
	fed(t, x, chainOf(500, 1, "a"))
	other := chainOf(800, 2, "b")
	if x.Feed(other[:700]) {
		t.Fatal("the index answers for another chain before replaying it")
	}
	<-x.Replayed()
	read := x.Read()
	if !x.Feed(other) {
		t.Fatal("the index does not answer for the chain it replayed")
	}
	answersAsWalks(t, x, other, "after the replay")
	if n := x.Read() - read; n != 100 {
		t.Errorf("after the replay a feed read %d lines, want the 100 new ones", n)
	}
}

// roundOf is what one round costs the index once it holds n lines: the
// lines it reads and the bytes it allocates, fed ten new lines and asked
// what every reader of a round asks for each agent.
func roundOf(t *testing.T, n int) (read int64, bytes uint64) {
	t.Helper()
	lines := chainOf(n+10, 3, "a")
	x := &Index{agents: map[string]*folds{}}
	fed(t, x, lines[:n])
	was := x.Read()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if !x.Feed(lines) {
		t.Fatal("the index does not answer for the lines it read on from")
	}
	for _, a := range []string{"hub", "builder-1", "builder-2", "fixer"} {
		x.ClosedSince(a)
		x.FreshAsked(a)
		x.AccountAsked(a)
		x.Ending(a)
		x.RunsOf(a)
		x.Ended(a)
		x.LastStart(a)
	}
	x.QueuedSince()
	x.LastQueued()
	runtime.ReadMemStats(&after)
	return x.Read() - was, after.TotalAlloc - before.TotalAlloc
}

// A round reads only the lines new since the last, and allocates as much,
// with a thousand lines held as with half a million.
//
// What it costs when this fails: a round's cost grows with the fleet's
// history, until the Engine's worker is the machine's load.
func TestARoundReadsTheSameAtAThousandAndHalfAMillionLines(t *testing.T) { //nolint:paralleltest // serial: it reads the process's allocations
	small, smallBytes := roundOf(t, 1_000)
	large, largeBytes := roundOf(t, 500_000)
	if small != 10 || large != 10 {
		t.Errorf("a round read %d lines at 1,000 and %d at 500,000, want the 10 new ones", small, large)
	}
	if largeBytes > smallBytes+smallBytes/10+1024 {
		t.Errorf("a round allocated %d bytes at 1,000 lines and %d at 500,000", smallBytes, largeBytes)
	}
}
