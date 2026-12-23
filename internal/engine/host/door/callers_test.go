package door

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A call open, and one that ended, is a caller's; the Engine's own calls,
// its loops' and its check of its door, and "are you up", which a menu
// bar's icon asks, are no one's. The Engine's own are the ones it marked: a
// call that names itself skein-engine and has no mark, or another's, as an old
// Engine's client makes, is a caller's.
//
// What it costs when this fails: the Engine ends under a command that waits
// for its answer, or its own check of itself keeps it up for good.
func TestTheDoorKnowsWhoCalls(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		asker, mark, path string
		counts            bool
	}{
		{"skein agent", "", FleetsPath, true},
		{"", "", FleetsPath, true},
		{spec.EngineProgram, "its own", FleetsPath, false},
		{spec.EngineProgram, "", FleetsPath, true},
		{spec.EngineProgram, "another's", FleetsPath, true},
		{"skein agent", "", UpPath, false},
	} {
		calls := newCallers(func() time.Time { return at })
		calls.own = func(h http.Header) bool { return h.Get(spec.EngineOwnHeader) == "its own" }
		during := ""
		h := calls.count(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { during, _ = calls.asked() }))
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.path, nil)
		r.Header.Set(spec.EngineAskerHeader, c.asker)
		if c.mark != "" {
			r.Header.Set(spec.EngineOwnHeader, c.mark)
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
		open, last := calls.asked()
		if (during != "") != c.counts || open != "" || last.Equal(at) != c.counts {
			t.Errorf("%q, marked %q, on %s: open %q while it ran, %q after, last %v; want counted %v", c.asker, c.mark, c.path, during, open, last, c.counts)
		}
	}
}

// While the door is held a call waits, and then goes on or is told that the
// Engine is down; a call open, the Engine's own write among them, or one
// ended since the last look, refuses the hold, and the Engine's own read does
// not.
//
// What it costs when this fails: a start typed as the Engine stops is
// written to a fleet nothing runs any more, and never happens.
func TestAHeldDoorKeepsCallsWaiting(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	call := func(c *callers, asker, method string, during func()) int {
		r := httptest.NewRequestWithContext(t.Context(), method, FleetsPath, nil)
		r.Header.Set(spec.EngineAskerHeader, asker)
		c.own = func(h http.Header) bool { return h.Get(spec.EngineAskerHeader) == spec.EngineProgram }
		w := httptest.NewRecorder()
		c.count(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { during() })).ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range []struct {
		asker, method string
		holds         bool
	}{
		{"skein agent send", http.MethodPost, false},
		{"skein agent", http.MethodGet, false},
		{spec.EngineProgram, http.MethodPost, false},
		{spec.EngineProgram, http.MethodGet, true},
	} {
		calls := newCallers(func() time.Time { return at })
		call(calls, c.asker, c.method, func() {
			if got := calls.hold(); got != c.holds {
				t.Errorf("held under %s's open %s: %v, want %v", c.asker, c.method, got, c.holds)
			}
		})
	}
	calls := newCallers(func() time.Time { return at })
	call(calls, "skein agent send", http.MethodPost, func() {})
	if calls.hold() {
		t.Error("held though a call ended since the last look")
	}
	for _, gone := range []bool{false, true} {
		calls.asked()
		if !calls.hold() {
			t.Fatal("not held with no call open")
		}
		ran, code := false, make(chan int, 1)
		go func() { code <- call(calls, "skein agent send", http.MethodPost, func() { ran = true }) }()
		select {
		case <-code:
			t.Fatal("a call was answered while the door was held")
		case <-time.After(50 * time.Millisecond):
		}
		calls.letIn(gone)
		if got := <-code; ran == gone || (got == http.StatusServiceUnavailable) != gone {
			t.Errorf("let in, gone %v: ran %v with %d", gone, ran, got)
		}
	}
}
