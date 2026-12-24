package door

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A put of the time held already is that reading worded again: its report is
// the new one, and it is no newer for it. A build under way still is, one that
// failed still did, and a reading a Command outdated stays so, and so does the
// one the build then under way puts, which began before the Command.
//
// What it costs when this fails: an agent's turn that begins just after a
// Command makes the reading from before it look fresh, and status says of
// the agent what the Command changed.
func TestAReadingWordedAgainIsNoNewer(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 23, 16, 0, 0, 0, time.UTC)
	now := at
	h := newReadings(&now)
	put := func(at time.Time, report string) {
		h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(report), World: []byte(`{}`)})
	}
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	now = at.Add(time.Second)
	h.change("acme") // while the first build reads
	now = at.Add(2 * time.Second)
	put(now, `{"n":1}`)
	put(now, `{"n":2}`)
	if got := h.read("acme"); got.Report != nil || !got.Stale {
		t.Errorf("worded again, a reading a Command outdated is handed out: %+v", got)
	}
	now = at.Add(3 * time.Second)
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	now = at.Add(4 * time.Second)
	put(now, `{"n":3}`)
	held := now
	if got := h.read("acme"); string(got.Report) != `{"n":3}` || got.Rebuilding {
		t.Fatalf("the next whole reading: %+v", got)
	}
	now = at.Add(5 * time.Second)
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	now = at.Add(6 * time.Second)
	h.change("acme")
	now = at.Add(7 * time.Second)
	put(held, `{"n":4}`)
	if got := h.read("acme"); !got.Rebuilding || !got.At.Equal(held) {
		t.Errorf("worded again mid build: %+v, want it building and of its own time", got)
	}
	put(now, `{"n":5}`)
	if got := h.read("acme"); got.Report != nil {
		t.Errorf("the build began before the Command, and its reading is handed out: %+v", got)
	}
	now = at.Add(8 * time.Second)
	h.put(spec.EngineReadingPut{Project: "acme", Failed: "no list"})
	put(at.Add(7*time.Second), `{"n":6}`)
	if got := h.read("acme"); got.Failed != "no list" {
		t.Errorf("worded again after a failed build: %+v, want the failure still said", got)
	}
}
