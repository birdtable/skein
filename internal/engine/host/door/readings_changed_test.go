package door

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Command that did something to a fleet outdates the reading held of it: it
// is handed out stale and with no report, however young, its world kept, and
// the next is asked for at once. Only a build begun after the Command answers
// again: one under way as it was done, or a put dated before it that says no
// build began, may have read the fleet as it was.
//
// What it costs when this fails: a person stops an agent, is told it stood
// down, and status says it is idle until the worker's next round.
func TestAChangeOutdatesTheReadingBeforeIt(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	now := at
	h := readingsAt(&now)
	told := 0
	h.stale = func(string) { told++ }
	second := func(n int) { now = at.Add(time.Duration(n) * time.Second) }
	put := func(n string) {
		h.put(spec.EngineReadingPut{Project: "acme", At: now, Report: json.RawMessage(n), World: json.RawMessage(`{"w":` + n + `}`)})
	}
	outdated := func(when, n string) {
		t.Helper()
		if got := h.read("acme"); !got.Stale || got.None || got.Report != nil || string(got.World) != `{"w":`+n+`}` {
			t.Errorf("%s: read %+v, want it stale, with no report and the world %s", when, got, n)
		}
	}
	whole := func(when, n string) {
		t.Helper()
		if got := h.read("acme"); got.Stale || string(got.Report) != n {
			t.Errorf("%s: read %+v, want the whole reading %s", when, got, n)
		}
	}

	put(`1`)
	whole("before any change", `1`)
	second(1)
	h.change("acme")
	outdated("after a change", `1`)
	if told != 1 {
		t.Errorf("the change's next read asked for %d builds, want 1", told)
	}

	second(2)
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	second(3)
	h.change("acme")
	second(4)
	put(`2`)
	outdated("a build under way at the change, put after it", `2`)

	h.put(spec.EngineReadingPut{Project: "acme", At: at.Add(2 * time.Second), Report: json.RawMessage(`3`), World: json.RawMessage(`{"w":3}`)})
	outdated("a put with no build begun, dated before the change", `3`)

	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	second(5)
	put(`4`)
	whole("a build begun after the change", `4`)
}

// The door outdates a fleet's reading as its worker says what it did with a
// Command: as an action lands, as it answers, and as it ends with the Command
// in hand, which may be partly applied. A Command only taken has done nothing,
// and one fleet's leaves another's reading as it was.
//
// What it costs when this fails: status after a person's own stop, start or
// send answers from a reading taken before it.
func TestWhatAWorkerDidOutdatesItsFleetsReading(t *testing.T) {
	t.Parallel()
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml"}, {Name: "tidy", File: "/box/tidy/skein.toml"}}}
	c := newCommands(time.Now)
	s := httptest.NewServer(serving(newInside(k), c, newRouteStats(time.Now), func() {}))
	t.Cleanup(s.Close)
	ok := func(what string, code int) {
		t.Helper()
		if code != http.StatusOK {
			t.Fatalf("%s: %d", what, code)
		}
	}
	reads := func(fleet string) spec.EngineReading {
		t.Helper()
		var got spec.EngineReading
		ok("the read", served(t, s, http.MethodPost, ReadingReadPath, spec.EngineLaunchAsk{Contract: spec.DoorVersion, Project: fleet}, &got))
		return got
	}
	put := func(fleet string) {
		t.Helper()
		for change := time.Now(); !time.Now().After(change); { // the clock's next step, past the change before it
		}
		for _, m := range []spec.EngineReadingPut{{Building: true}, {At: time.Now(), Report: json.RawMessage(`{"n":1}`)}} {
			m.Contract, m.Project = spec.DoorVersion, fleet
			ok("the put", served(t, s, http.MethodPost, ReadingPutPath, m, nil))
		}
		if got := reads(fleet); got.Report == nil {
			t.Fatalf("a whole put read %+v", got)
		}
	}
	taken := func() string {
		t.Helper()
		var q spec.EngineQueued
		ok("the Command", served(t, s, http.MethodPost, ApplyPath, startCmd("d"), &q))
		ok("the worker's ask", served(t, s, http.MethodGet, PendingPath+"?fleet=acme&wait=5s", nil, nil))
		if got := reads("acme"); got.Report == nil {
			t.Errorf("a Command only taken outdated the reading: %+v", got)
		}
		return q.ID
	}
	outdated := func(when string) {
		t.Helper()
		if got := reads("acme"); got.Report != nil || !got.Stale {
			t.Errorf("%s: the reading before it is still handed out: %+v", when, got)
		}
	}
	did := []spec.EngineAction{{Action: "started hub", Outcome: spec.EngineActionDone}}
	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // the worker has asked
	put("tidy")

	put("acme")
	id := taken()
	ok("an action landed", served(t, s, http.MethodPost, LandedPath, spec.EngineLanded{Contract: spec.DoorVersion, ID: id, Actions: did}, nil))
	outdated("as an action landed")
	put("acme")
	ok("the answer", served(t, s, http.MethodPost, AppliedPath, spec.EngineApplied{Contract: spec.DoorVersion, ID: id, Actions: did}, nil))
	outdated("as the worker answered")

	put("acme")
	taken()
	c.ended("acme", "exit 1")
	outdated("as its loop ended")
	if got := reads("tidy"); got.Report == nil {
		t.Errorf("acme's Commands outdated tidy's reading: %+v", got)
	}
}

// The reading is outdated before the Command's caller has its answer, so the
// status it runs next cannot find the one before.
//
// What it costs when this fails: a status typed at once after a stop now and
// then still shows the agent as it was.
func TestTheReadingIsOutdatedBeforeTheCallerIsAnswered(t *testing.T) {
	t.Parallel()
	c := newCommands(time.Now)
	var told []string
	c.tells(func(fleet string) {
		for id, h := range c.byID { // c.mu is held by who tells
			if h.cmd.Fleet == fleet && h.applied.ID == id && isDone(h) {
				t.Errorf("%s was answered before %s's reading was outdated", id, fleet)
			}
		}
		told = append(told, fleet)
	})
	hold := func(id, fleet string) {
		c.byID[id] = &held{cmd: spec.EngineCommand{ID: id, Fleet: fleet}, done: make(chan struct{}), by: fleet}
	}
	hold("one", "acme")
	hold("two", "tidy")
	hold("machine", "")
	for _, id := range []string{"one", "machine"} {
		if err := c.answer(spec.EngineApplied{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	c.ended("tidy", "exit 1")
	if len(told) != 2 || told[0] != "acme" || told[1] != "tidy" {
		t.Errorf("told of %q, want acme and tidy, and nothing of the machine's own Command", told)
	}
}
