package door

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Command in hand when its worker ends is answered at once as not
// answered, with not ready's code, since it may be partly applied and
// nobody applies it again; the caller does not wait its bound. What the end
// answers is that worker's alone: a Command it answered keeps the answer it
// was given, one another fleet's worker holds is not touched, and one still
// queued, taken by none, waits for the worker that will take it.
//
// It fails when the Command in hand is not answered at the worker's end:
// "still open after its worker ended", its caller waiting the bound.
//
// What it costs when this fails: a worker killed or crashed with a Command
// in hand leaves its caller waiting its whole bound for "has not said it is
// done".
func TestACommandInHandIsAnsweredWhenItsWorkerEnds(t *testing.T) {
	t.Parallel()
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml"}, {Name: "tidy", File: "/box/tidy/skein.toml"}}}
	c := newCommands(time.Now)
	mux := http.NewServeMux()
	commandRoutes(mux, k, c)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)

	apply := func(fleet string) string {
		t.Helper()
		m := startCmd("d")
		m.Fleet, m.File = fleet, "/box/"+fleet+"/skein.toml"
		var q spec.EngineQueued
		if code := served(t, s, http.MethodPost, ApplyPath, m, &q); code != http.StatusOK {
			t.Fatalf("%s's Command: %d", fleet, code)
		}
		return q.ID
	}
	take := func(fleet, want string) {
		t.Helper()
		var got spec.EngineCommand
		if code := served(t, s, http.MethodGet, PendingPath+"?fleet="+fleet+"&wait=1s", nil, &got); code != http.StatusOK || got.ID != want {
			t.Fatalf("%s's worker took %d %+v, want %s", fleet, code, got, want)
		}
	}
	read := func(id string) (int, spec.EngineApplied) {
		var a spec.EngineApplied
		return served(t, s, http.MethodGet, AppliedPath+"/"+id, nil, &a), a
	}
	notAnswered := func(code int, a spec.EngineApplied) bool {
		return code == http.StatusOK && a.Code == ending.Code(ending.NotReady) && len(a.Actions) == 1 && a.Actions[0].Outcome == spec.EngineActionNotAnswered
	}

	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // each worker has asked
	served(t, s, http.MethodGet, PendingPath+"?fleet=tidy", nil, nil)
	inHand := apply("acme")
	take("acme", inHand)
	finished := apply("acme")
	take("acme", finished)
	if code := served(t, s, http.MethodPost, AppliedPath, spec.EngineApplied{Contract: spec.DoorVersion, ID: finished}, nil); code != http.StatusOK {
		t.Fatalf("the worker's answer: %d", code)
	}
	tidys := apply("tidy")
	take("tidy", tidys)
	queued := apply("acme") // taken by none

	c.ended("acme", "exit 0")

	if code, a := read(inHand); !notAnswered(code, a) {
		t.Errorf("the Command in hand when its worker ended: %d %+v, still open after its worker ended, want not answered, not ready's code", code, a)
	}
	if code, a := read(finished); code != http.StatusOK || a.Code != 0 || len(a.Actions) != 0 {
		t.Errorf("the Command its worker answered: %d %+v, want the answer it was given", code, a)
	}
	for name, id := range map[string]string{"tidy's worker's Command in hand": tidys, "the Command no worker took": queued} {
		if code, _ := read(id); code != http.StatusAccepted {
			t.Errorf("%s, after acme's worker's end: %d, want 202, still open", name, code)
		}
	}
	c.ended("tidy", "killed by terminated")
	if code, a := read(tidys); !notAnswered(code, a) {
		t.Errorf("tidy's Command in hand when its worker ended: %d %+v, want not answered, not ready's code", code, a)
	}
	if code, _ := read(queued); code != http.StatusAccepted {
		t.Errorf("the Command no worker took, after both ends: %d, want 202: the bound answers it", code)
	}
}
