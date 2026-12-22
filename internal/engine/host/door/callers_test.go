package door

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A call open, and one that ended, is a caller's; the Engine's own calls,
// its workers' and its check of its door, and "are you up", which a menu
// bar's icon asks, are no one's.
//
// What it costs when this fails: the Engine ends under a command that waits
// for its answer, or its own check of itself keeps it up for good.
func TestTheDoorKnowsWhoCalls(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		asker, path string
		counts      bool
	}{
		{"skein status", FleetsPath, true},
		{"", FleetsPath, true},
		{WorkerAsker, FleetsPath, false},
		{spec.EngineProgram, FleetsPath, false},
		{"skein status", UpPath, false},
	} {
		calls := newCallers(func() time.Time { return at })
		during := ""
		h := calls.count(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { during, _ = calls.asked() }))
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.path, nil)
		r.Header.Set(spec.EngineAskerHeader, c.asker)
		h.ServeHTTP(httptest.NewRecorder(), r)
		open, last := calls.asked()
		if (during != "") != c.counts || open != "" || last.Equal(at) != c.counts {
			t.Errorf("%q on %s: open %q while it ran, %q after, last %v; want counted %v", c.asker, c.path, during, open, last, c.counts)
		}
	}
}
