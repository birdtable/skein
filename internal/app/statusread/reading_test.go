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

// A command takes the Engine's reading only where it is whole and young,
// and says its age first; a stale one is said so, with why the rounds since
// failed to build another, and read live, and no
// reading, no report or no Engine is read live (R5: never an empty
// reading taken for a fleet with nothing in it).
//
// What it costs when this fails: status and send answer from a reading
// minutes old without saying so, or print an empty fleet where the Engine
// had not read it yet; or a reading hours old says only its age, and a
// person asks whether the Engine runs its rounds at all.
func TestACommandTakesOnlyAWholeYoungReading(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	report := json.RawMessage(`{"project":"acme"}`)
	for name, c := range map[string]struct {
		p        planted
		live     bool
		wantLine string
	}{
		"young":      {planted{r: spec.EngineReading{At: now.Add(-1200 * time.Millisecond), Report: report}}, false, "the fleet, as the Engine read it 1.2s ago"},
		"rebuilding": {planted{r: spec.EngineReading{At: now.Add(-2 * time.Second), Report: report, Rebuilding: true}}, false, "the fleet, as the Engine read it 2s ago, a newer one building"},
		"failed":     {planted{r: spec.EngineReading{At: now.Add(-3 * time.Second), Report: report, Failed: "claude's list timed out"}}, false, "the fleet, as the Engine read it 3s ago; its last build failed: claude's list timed out"},
		"stale":      {planted{r: spec.EngineReading{At: now.Add(-42 * time.Second), Report: report, Stale: true}}, true, "the Engine's reading is 42s old, past 15s: read live"},
		"stale, failed": {planted{r: spec.EngineReading{At: now.Add(-4 * time.Hour), Report: report, Stale: true, Failed: "the round's world was not read whole: the agents' contexts"}}, true,
			"the Engine's reading is 4h0m0s old, past 15s: read live; its last build failed: the round's world was not read whole: the agents' contexts"},
		"behind a command": {planted{r: spec.EngineReading{At: now.Add(-2 * time.Second), Report: report, Stale: true}}, true,
			"the Engine's reading is from before the fleet's last command: read live"},
		"old":       {planted{r: spec.EngineReading{At: now.Add(-20 * time.Second), Report: report}}, true, "the Engine's reading is 20s old, past 15s: read live"},
		"none":      {planted{r: spec.EngineReading{None: true}}, true, ""},
		"no report": {planted{r: spec.EngineReading{At: now}}, true, ""},
		"no engine": {planted{err: errors.New("skein is not up")}, true, ""},
	} {
		got := KeptOf(t.Context(), c.p, "acme", now)
		if got.Live != c.live || got.Line != c.wantLine || (!c.live && string(got.Reading.Report) != string(report)) {
			t.Errorf("%s: live %v, line %q, report %s; want live %v, line %q", name, got.Live, got.Line, got.Reading.Report, c.live, c.wantLine)
		}
	}
}
