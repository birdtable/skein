package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// fleetLog is what one fleet's sessions wrote, its warnings among it.
type fleetLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *fleetLog) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *fleetLog) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// saidBy has each fleet's rounds print to its own writer for t.
func saidBy(t *testing.T, by map[string]*fleetLog) {
	t.Helper()
	swap(t, &Lines, func(project string) *look.Session {
		return NewConsole(look.Out(by[project]), look.Err(by[project]))
	})
}

// A watch prints its rounds, what it could not do and the line it stops on
// through its fleet's own session, and nothing on the process's streams. A
// roster read again gives the round after it a session that holds none of
// the changes said before.
//
// What it costs when this fails: with several fleets in one process, one
// fleet's log holds another's rounds, or a worker's memory grows with every
// line it ever printed.
func TestAWatchPrintsThroughItsFleetsOwnSession(t *testing.T) { //nolint:paralleltest // serial: it swaps Lines and the dry run, and takes the process's streams
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	dryRun(t, false)
	acme := &fleetLog{}
	saidBy(t, map[string]*fleetLog{"acme": acme})
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	var next *crew
	out, _ := capture(t, func() int {
		// a watch runs its first round whatever its context, then stops on it
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		watchFleet(ctx, fl)
		fl.out().Change("start %s", "builder")
		next = reread(t.Context(), fl)
		if err := os.WriteFile(p.file, []byte("not = [toml"), 0o600); err != nil {
			t.Fatal(err)
		}
		reread(t.Context(), next)
		return 0
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("the watch printed on the process's streams:\n%s", out)
	}
	says(t, "the fleet's log", acme.String(), "the rounds started", "plan acme", "the rounds stopped", "start      builder", "warning: ", "keep the roster they last read")
	if next == fl || next.out() == fl.out() || len(next.out().Changes()) != 0 {
		t.Errorf("the round after holds %q", next.out().Changes())
	}
}

// Two fleets' rounds printed side by side in one process each reach their
// own log whole, and neither holds a line of the other's.
//
// What it costs when this fails: whoever reads why their agent did not
// start reads another fleet's reason.
func TestTwoFleetsRoundsPrintApart(t *testing.T) { //nolint:paralleltest // serial: it swaps Lines
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	by := map[string]*fleetLog{"acme": {}, "tidy": {}}
	saidBy(t, by)
	var wg sync.WaitGroup
	for project := range by {
		fl, code := openFleet(envDirs(t), p.file)
		if fl == nil {
			t.Fatal(code)
		}
		own := *fl.Roster
		own.Project = project
		fl.Roster = &own
		fl.roundLines()
		wg.Go(func() {
			for i := range 50 {
				fl.printRound(plan.Plan{Project: project, Actions: []plan.Action{{Agent: project + "-hub", Do: plan.Queued, Position: i, Reason: "the cap"}}}, nil)
				fl.warn("%s could not be read", project)
			}
		})
	}
	wg.Wait()
	for project, other := range map[string]string{"acme": "tidy", "tidy": "acme"} {
		got := by[project].String()
		if n := strings.Count(got, project+"-hub"); n != 50 || strings.Count(got, project+" could not be read") != 50 || strings.Contains(got, other) {
			t.Errorf("%s's log holds %d of its 50 rounds, or %s's lines:\n%.600s", project, n, other, got)
		}
	}
}

// A Command's lines, in a log it may share, begin and end with whose they
// are: the fleet, the command, who asked, and how it ended.
//
// What it costs when this fails: a refusal in the Engine's log can't be
// traced to the fleet or the agent it was for.
func TestACommandsLinesNameItsFleetAndItsCaller(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry
	was := commandRuns[names.VerbRelease]
	t.Cleanup(func() { commandRuns[names.VerbRelease] = was })
	commandRuns[names.VerbRelease] = func(context.Context, string, map[string]string) int { con.Info("its own line"); return 5 }
	for _, c := range []struct{ caller, who string }{{"hub", "hub"}, {"", "operator"}} {
		out, _ := capture(t, func() int {
			return doCommand(t.Context(), "", spec.EngineCommand{Command: names.VerbRelease, Fleet: "acme", Caller: c.caller}).Code
		})
		whose := "acme's " + names.VerbRelease + ", asked by " + c.who
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 3 || !strings.Contains(lines[0], whose+": begins") || !strings.Contains(lines[2], whose+": ended refused") {
			t.Errorf("a command asked by %s said:\n%s", c.who, out)
		}
	}
}
