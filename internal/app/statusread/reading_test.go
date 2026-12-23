package statusread

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// planted answers each read with its reading, or its error.
type planted struct {
	r   spec.EngineReading
	err error
}

func (p planted) Reading(context.Context, string) (spec.EngineReading, error) { return p.r, p.err }

// Status takes the Engine's reading only where it is whole and young, and
// says its age first; one past 15 s is said so and read live, and is handed on
// for a live read that does not end while it is no older than two minutes. One
// whose next build failed is read live at any age, saying why, and is never
// handed on. No reading, one a Command outdated, which has no report, or no
// Engine is read live (R5: never an empty reading taken for a fleet with
// nothing in it), and a reading's world is handed on whichever way status reads.
//
// What it costs when this fails: status answers from a reading minutes old
// though it could read the fleet, or from one hours old when it could not; or
// it prints an empty fleet where the Engine had not read it yet; or an agent
// still reads idle after a round that could not read it.
func TestACommandTakesOnlyAWholeYoungReading(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	report := json.RawMessage(`{"project":"acme"}`)
	for name, c := range map[string]struct {
		p        planted
		live     bool
		older    bool
		wantLine string
	}{
		"young":      {planted{r: spec.EngineReading{At: now.Add(-1200 * time.Millisecond), Report: report}}, false, false, "the fleet, as the Engine read it 1.2s ago"},
		"rebuilding": {planted{r: spec.EngineReading{At: now.Add(-2 * time.Second), Report: report, Rebuilding: true}}, false, false, "the fleet, as the Engine read it 2s ago, a newer one building"},
		"failed": {planted{r: spec.EngineReading{At: now.Add(-3 * time.Second), Report: report, Failed: "claude's list timed out"}}, true, false,
			"the Engine's reading is 3s old, and its last build failed: claude's list timed out: read live"},
		"stale": {planted{r: spec.EngineReading{At: now.Add(-47 * time.Second), Report: report, Stale: true}}, true, true,
			"the Engine's reading is 47s old, past 15s: read live"},
		"old, not told stale": {planted{r: spec.EngineReading{At: now.Add(-20 * time.Second), Report: report}}, true, true,
			"the Engine's reading is 20s old, past 15s: read live"},
		"at the oldest": {planted{r: spec.EngineReading{At: now.Add(-2 * time.Minute), Report: report, Stale: true}}, true, true,
			"the Engine's reading is 2m0s old, past 15s: read live"},
		"too old": {planted{r: spec.EngineReading{At: now.Add(-4 * time.Hour), Report: report, Stale: true, Failed: "claude's list timed out"}}, true, false,
			"the Engine's reading is 4h0m0s old, and its last build failed: claude's list timed out: read live"},
		"none":     {planted{r: spec.EngineReading{None: true}}, true, false, ""},
		"outdated": {planted{r: spec.EngineReading{At: now, Stale: true, World: json.RawMessage(`{"w":1}`)}}, true, false, ""},
		"outdated and old": {planted{r: spec.EngineReading{At: now.Add(-20 * time.Second), Stale: true, World: json.RawMessage(`{"w":1}`)}}, true, false,
			"the Engine's reading is 20s old, past 15s: read live"},
		"no engine": {planted{err: errors.New("skein is not up")}, true, false, ""},
	} {
		got := KeptOf(t.Context(), c.p, "acme", now)
		if got.Live != c.live || got.Older != c.older || got.Line != c.wantLine || ((!c.live || c.older) && string(got.Reading.Report) != string(report)) {
			t.Errorf("%s: live %v, older %v, line %q, report %s; want live %v, older %v, line %q", name, got.Live, got.Older, got.Line, got.Reading.Report, c.live, c.older, c.wantLine)
		}
		if string(got.World) != string(c.p.r.World) {
			t.Errorf("%s: handed on the world %s, want %s", name, got.World, c.p.r.World)
		}
	}
}
