package loop

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// liveLog is a log whose agents last ran an hour before at.
type liveLog struct {
	Log
	at time.Time
}

func (l liveLog) Runs(string) plan.Runs { return plan.Runs{Last: l.at.Add(-time.Hour)} }

type liveHost struct {
	Host
	log liveLog
	err error
}

func (h liveHost) Log() (Log, error) { return h.log, h.err }

// The live work of a down on-demand agent: a commit its folder was last read
// to hold unpushed, never its ticket. A folder that could not be read, or was
// not read yet, starts nothing and is said to be unread; an agent running or held down by a person is
// not asked about; and an unread log or a restart turned off asks nothing.
//
// What it costs when this fails: an agent that crashed mid-ticket stays
// down until a person looks, or one a person parked starts again.
func TestTheLiveWorkOfADownAgentIsItsUnsavedWork(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0)
	od := func(name string) plan.Agent { return plan.Agent{Name: name, OnDemand: true} }
	parked := od("parked")
	parked.Parked = true
	agents := []plan.Agent{od("builder-1"), od("builder-2"), od("builder-3"), od("clean"), od("running"), od("asked"), parked}
	world := func() plan.World {
		return plan.World{Sweep: plan.Sweep{Restart: true}, Observed: map[string]plan.Observed{
			"running": {Held: true}, "asked": {Ended: plan.EndedAsked},
		}}
	}
	zero, one := 0, 1
	var asked []string
	c := &Crew{Agents: agents, DownWork: func(_ context.Context, down []Down) map[string]*spec.ShownWork {
		for _, a := range down {
			if !a.RanAt.Equal(at.Add(-time.Hour)) {
				t.Errorf("%s: asked with its last run at %v", a.Name, a.RanAt)
			}
			asked = append(asked, a.Name)
		}
		return map[string]*spec.ShownWork{
			"builder-2": {Dirty: &zero, Unpushed: &one, Why: "1 commit not pushed"},
			"builder-3": {Why: "git status could not be read"},
			"clean":     {Dirty: &zero, Unpushed: &zero},
			"running":   {Dirty: &one, Unpushed: &zero, Why: "1 file changed"},
		}
	}}
	w := world()
	c.observeLive(t.Context(), &w, liveHost{log: liveLog{at: at}})
	want := map[string]string{"builder-2": "1 commit not pushed"}
	unread := map[string]string{"builder-1": "not read since its last run", "builder-3": "git status could not be read"}
	for _, a := range agents {
		if got := w.Observed[a.Name].Live; got != want[a.Name] {
			t.Errorf("%s: live %q, want %q", a.Name, got, want[a.Name])
		}
		if got := w.Observed[a.Name].LiveUnread; got != unread[a.Name] {
			t.Errorf("%s: unread %q, want %q", a.Name, got, unread[a.Name])
		}
	}
	if want := []string{"builder-1", "builder-2", "builder-3", "clean"}; !slices.Equal(asked, want) {
		t.Errorf("asked for the work of %v, want of the agents down alone: %v", asked, want)
	}
	asked = nil
	if w.Observed["builder-1"].RanAt != at.Add(-time.Hour) {
		t.Errorf("its last start was not read: %v", w.Observed["builder-1"].RanAt)
	}
	for name, h := range map[string]liveHost{"an unread log": {err: errors.New("unread")}, "restart off": {log: liveLog{at: at}}} {
		w := world()
		w.Sweep.Restart = name != "restart off"
		c.observeLive(t.Context(), &w, h)
		for n, o := range w.Observed {
			if o.Live != "" {
				t.Errorf("%s: %s has live work %q", name, n, o.Live)
			}
		}
		if len(asked) != 0 {
			t.Errorf("%s: asked for the work of %v", name, asked)
		}
	}
}
