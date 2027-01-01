package statusread

import (
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A report asks the process table of each agent's own sessions, so what it
// asks grows with the roster and not with its square, and it still finds the
// session an agent's process was resumed into outside skein.
//
// What it costs when this fails: a round of a fleet of 44 looks a process up
// about 2,000 times more than it needs to, a quarter of the Engine's CPU; or a
// stop waits on a session that nobody runs.
func TestAReportAsksOnlyOfEachAgentsOwnSessions(t *testing.T) {
	t.Parallel()
	const agents, each, resumed = 20, 4, 3
	home := isolate.TempDir(t)
	d := paths.Dirs{Home: home, State: home, Data: home, Config: home}
	in := Input{Ledger: &ledger.Taken{}}
	var reads []spec.SessionRead
	for i := range agents {
		name, pid := fmt.Sprintf("builder-%d", i), 100+i
		in.Members = append(in.Members, Member{Name: name})
		if err := bound.Write(t.Context(), d, bound.Binding{Project: "acme", Agent: name, SessionID: "s-" + name, PID: &pid, PIDStart: "a", Cwd: home, Source: "startup", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		reads = append(reads, spec.SessionRead{Record: spec.Session{SessionID: "s-" + name, PID: pid, ProcStart: "a", Cwd: home, Status: spec.StatusIdle}})
	}
	reads[resumed].Record.SessionID = "resumed-by-hand"
	in.Gathered = gathered(t, in, reads, nil)

	asked := 0
	alive := func(int, string) spec.Tri { asked++; return spec.Yes }
	got := Reader{Dirs: d, Project: "acme", Alive: alive, Holder: alive, Now: time.Now}.Report(t.Context(), in)
	t.Logf("%d agents: %d asks", agents, asked)
	if asked > agents*each {
		t.Errorf("a report of %d agents asked after a process %d times, want at most %d for each agent", agents, asked, each)
	}
	for i, a := range got.Agents {
		if want := reads[i].Record.SessionID; (a.Resumed != "") != (i == resumed) || a.Session != want {
			t.Errorf("%s runs %q, its resume said as %q, want %q", a.Name, a.Session, a.Resumed, want)
		}
	}
}
