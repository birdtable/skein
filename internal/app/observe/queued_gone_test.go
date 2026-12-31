package observe

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A held start of an unknown agent reads queued where its process is gone,
// as the app reads it, and one that may run is left unknown (R5).
//
// What it costs when this fails: status says unknown of an agent the plan
// queued, or queued of one that runs.
func TestAGoneAgentsHeldStartReadsQueued(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	for _, agent := range []string{"builder-2", "builder-3"} {
		if err := ledger.Append(d, ledger.Line{Schema: 1, At: at, Project: "acme", Agent: agent, Action: ledger.Queued, Reason: "cap 4 reached"}); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		name             string
		gone             bool
		state, why, note string
	}
	rows := []row{{name: "builder-2", gone: true, state: string(contract.Unknown)}, {name: "builder-3", state: string(contract.Unknown)}}
	MarkQueued(d, "acme", rows, func(r *row) (string, bool, *string, *string, *string) {
		return r.name, r.gone, &r.state, &r.why, &r.note
	})
	if rows[0].state != string(contract.Queued) || rows[0].why != StatusWhy("cap 4 reached") || rows[1].state != string(contract.Unknown) {
		t.Errorf("%+v", rows)
	}
}
