package loop

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// countStand is a Stand that counts each read of a folder and says what
// dirty says of it: unread where nil.
type countStand struct {
	Stand
	reads map[string]int
	dirty map[string]*int
}

func (countStand) Dir(a plan.Agent) string { return "/agents/" + a.Name }
func (s countStand) Unsaved(_ context.Context, dir string, _ bool) (string, spec.Settled) {
	s.reads[dir]++
	d := s.dirty[dir]
	if d == nil {
		return "git status could not be read", spec.Settled{}
	}
	zero := 0
	if *d > 0 {
		return "1 file changed", spec.Settled{Dirty: d, Unpushed: &zero}
	}
	return "", spec.Settled{Dirty: d, Unpushed: &zero}
}

// A down on-demand agent's folder changes only by hand while no session runs
// in it, yet every round of the Engine's worker read it with git, one status
// a folder a round, most of a held fleet's CPU. A worker's rounds keep what
// they read of each folder, until the agent runs again or liveKeptFor has
// passed, so a change by hand is still read; a folder that could not be read
// is kept the same way. A crew that keeps nothing, a command's own plan,
// reads every time.
//
// What it costs when this fails: a fleet whose agents are all down spends a
// git status per agent per round, and a worker a fifth of a core.
func TestADownAgentsFolderIsReadOncePerRunAndKeptAWhile(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0)
	now := at
	zero, one := 0, 1
	s := countStand{reads: map[string]int{}, dirty: map[string]*int{"/agents/clean": &zero, "/agents/dirty": &one}}
	agents := []plan.Agent{{Name: "clean", OnDemand: true}, {Name: "dirty", OnDemand: true}, {Name: "unread", OnDemand: true}}
	c := &Crew{Agents: agents, Stand: s, Lived: LiveKept{}, Now: func() time.Time { return now }}
	round := func(last time.Time) plan.World {
		w := plan.World{Sweep: plan.Sweep{Restart: true}, Observed: map[string]plan.Observed{}}
		c.observeLive(t.Context(), &w, liveHost{log: liveLog{at: last}})
		return w
	}
	for range 3 {
		w := round(at)
		if w.Observed["dirty"].Live != "1 file changed" || w.Observed["clean"].Live != "" {
			t.Fatalf("live: %+v", w.Observed)
		}
	}
	if s.reads["/agents/clean"] != 1 || s.reads["/agents/dirty"] != 1 || s.reads["/agents/unread"] != 1 {
		t.Errorf("three rounds read %v, want each folder once, the unread one too", s.reads)
	}

	round(at.Add(time.Minute)) // they ran again since
	if s.reads["/agents/clean"] != 2 {
		t.Errorf("a new run is read again: %v", s.reads)
	}
	now = now.Add(liveKeptFor)
	round(at.Add(time.Minute))
	if s.reads["/agents/clean"] != 3 {
		t.Errorf("past liveKeptFor it is read again: %v", s.reads)
	}

	c.Lived = nil
	round(at.Add(time.Minute))
	round(at.Add(time.Minute))
	if s.reads["/agents/clean"] != 5 {
		t.Errorf("a crew that keeps nothing reads every round: %v", s.reads)
	}
}

// A git slower than its limit reads no folder, and a fleet kept for months
// has dozens down: each round of the Engine's worker read every one of them
// again, about seven git programs each. A round reads at most 8 anew, every
// folder gets its turn, and one unread is not asked again for liveKeptFor.
//
// What it costs when this fails: hundreds of git programs a round, on the
// machine whose git was already too slow to answer.
func TestARoundReadsAFewFoldersAnewThoughGitAnswersNone(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0)
	now := at
	s := countStand{reads: map[string]int{}, dirty: map[string]*int{}}
	var agents []plan.Agent
	for i := range 80 {
		agents = append(agents, plan.Agent{Name: fmt.Sprintf("a%02d", i), OnDemand: true})
	}
	c := &Crew{Agents: agents, Stand: s, Lived: LiveKept{}, Now: func() time.Time { return now }}
	total := func() (n int) {
		for _, r := range s.reads {
			n += r
		}
		return n
	}
	round := func() (reads int, w plan.World) {
		was := total()
		w = plan.World{Sweep: plan.Sweep{Restart: true}, Observed: map[string]plan.Observed{}}
		c.observeLive(t.Context(), &w, liveHost{log: liveLog{at: at}})
		now = now.Add(time.Second)
		return total() - was, w
	}
	for i := range 12 {
		n, w := round()
		if want := []int{8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 0, 0}[i]; n != want {
			t.Fatalf("round %d read %d folders, want %d", i+1, n, want)
		}
		for name, o := range w.Observed {
			if o.Live != "" {
				t.Errorf("%s: an unread folder is live work %q", name, o.Live)
			}
		}
	}
	if len(s.reads) != 80 {
		t.Errorf("%d of 80 folders had a turn", len(s.reads))
	}

	// past liveKeptFor the oldest are read first, and work already read
	// stands until its folder's turn
	one := 1
	s.dirty["/agents/a79"] = &one
	now = at.Add(2 * liveKeptFor)
	for range 10 {
		round()
	}
	now = now.Add(liveKeptFor)
	if _, w := round(); w.Observed["a79"].Live != "1 file changed" {
		t.Errorf("a79's work was let go while its folder waited: %+v", w.Observed["a79"])
	}
}

// stopStand is countStand for a stop, which also logs and refuses.
type stopStand struct{ countStand }

func (stopStand) Log(context.Context, string, Event, string, *int) {}
func (stopStand) Refuse(context.Context, string, Request)          {}

// What a round keeps of a folder is for the revive alone. A stop, and the
// stand-down that closes through it, reads the folder again, so one kept as
// unread, or as clean, never closes a session on that. A served reading
// beside the round keeps nothing and reads all 80: the limit is a round's.
//
// What it costs when this fails: a session is closed over unsaved work that
// git was too slow to show a round.
func TestAStopReadsTheFolderAgainWhateverARoundKept(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0)
	zero := 0
	s := countStand{reads: map[string]int{}, dirty: map[string]*int{}}
	var agents []plan.Agent
	for i := range 80 {
		agents = append(agents, plan.Agent{Name: fmt.Sprintf("a%02d", i), OnDemand: true})
	}
	c := &Crew{Agents: agents, Stand: stopStand{s}, Lived: LiveKept{}, Now: func() time.Time { return at }}
	read := func(by *Crew) {
		w := plan.World{Sweep: plan.Sweep{Restart: true}, Observed: map[string]plan.Observed{}}
		by.observeLive(t.Context(), &w, liveHost{log: liveLog{at: at}})
	}
	read(c)
	served := *c
	served.Lived = nil
	read(&served)
	if s.reads["/agents/a00"] != 2 || s.reads["/agents/a79"] != 1 {
		t.Fatalf("a round and a served reading read %v", s.reads)
	}

	stop := Stopping{Name: "a00", Dir: "/agents/a00"}
	out := c.CloseStopped(t.Context(), stop)
	if s.reads["/agents/a00"] != 3 || !out.Unsaved || !out.Unchecked {
		t.Errorf("a stop of an unread folder kept by a round: %d reads, %+v", s.reads["/agents/a00"], out)
	}
	c.Lived["/agents/a00"] = liveSeen{ran: at, at: at} // as a clean reading is kept
	one := 1
	s.dirty["/agents/a00"], s.dirty["/agents/a01"] = &one, &zero
	out = c.CloseStopped(t.Context(), stop)
	if s.reads["/agents/a00"] != 4 || !out.Unsaved || out.Unchecked {
		t.Errorf("a stop of a folder kept clean and changed since: %d reads, %+v", s.reads["/agents/a00"], out)
	}
}
