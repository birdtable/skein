package door

import (
	"net/http"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// I1, a Command in hand when its worker ends: the door answers it at once as
// not answered, with not ready's code, since it may be partly applied and
// nobody applies it again; the caller does not wait its bound. What it
// answers is the end of that worker's queue alone: a Command its worker
// answered keeps the answer it was given, one the other worker of the fleet
// holds is not touched, and one still queued, taken by none, waits for the
// worker that will take it.
//
// It fails when the Command in hand is not answered at the worker's end:
// "still open after its worker ended", its caller waiting the five minutes.
//
// What it costs when this fails: a worker killed or crashed with a Command
// in hand leaves its caller waiting its whole bound for "has not said it is
// done".
func TestI1ACommandInHandIsAnsweredWhenItsWorkerEnds(t *testing.T) {
	t.Parallel()
	h := newHandover(t, false)
	onCall := spec.OnCallQueue("acme")
	answered(t, h.ask(onCall, "0s"), "the worker on call's first ask") // it has asked: the door reads the roster for a worker
	inHand := h.apply()
	if got := answered(t, h.ask(onCall, "1s"), "the worker on call's ask"); got.cmd.ID != inHand {
		t.Fatalf("the worker on call took %+v, want %s", got.cmd, inHand)
	}
	finished := h.apply()
	if got := answered(t, h.ask(onCall, "1s"), "the worker on call's second ask"); got.cmd.ID != finished {
		t.Fatalf("the worker on call took %+v, want %s", got.cmd, finished)
	}
	h.done(finished)
	if _, err := h.k.Own(spec.Fleet{Name: "acme", File: acmeFile}); err != nil {
		t.Fatal(err)
	}
	owned := h.apply() // acme's own queue, taken by the owned worker
	if got := answered(t, h.ask("acme", "1s"), "the owned worker's ask"); got.cmd.ID != owned {
		t.Fatalf("the owned worker took %+v, want %s", got.cmd, owned)
	}
	queued := h.apply() // taken by none

	h.c.ended(onCall, "exit 0")

	read := func(id string) (int, spec.EngineApplied) {
		var a spec.EngineApplied
		code := served(t, h.s, http.MethodGet, AppliedPath+"/"+id, nil, &a)
		return code, a
	}
	if code, a := read(inHand); code != http.StatusOK || a.Code != 4 || len(a.Actions) != 1 || a.Actions[0].Outcome != spec.EngineActionNotAnswered {
		t.Errorf("the Command in hand when its worker ended: %d %+v, want answered at once, not answered, code 4", code, a)
	}
	if code, a := read(finished); code != http.StatusOK || a.Code != 0 || len(a.Actions) != 0 {
		t.Errorf("the Command its worker answered: %d %+v, want the answer it was given", code, a)
	}
	for name, id := range map[string]string{"the owned worker's Command in hand": owned, "the Command no worker took": queued} {
		if code, _ := read(id); code != http.StatusAccepted {
			t.Errorf("%s, after the worker on call's end: %d, want 202, still open", name, code)
		}
	}
	h.c.ended("acme", "killed by terminated")
	if code, a := read(owned); code != http.StatusOK || a.Code != 4 || a.Actions[0].Outcome != spec.EngineActionNotAnswered {
		t.Errorf("the owned worker's Command in hand when it ended: %d %+v, want not answered, code 4", code, a)
	}
	if code, _ := read(queued); code != http.StatusAccepted {
		t.Errorf("the Command no worker took, after both ends: %d, want 202: the bound answers it", code)
	}
}
