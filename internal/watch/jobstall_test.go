package watch

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A stalled slot is one note to its holder's lead, and a second round within
// the hour tells nothing; the same run working again and stalling later is a
// new stall, told again. A holder the roster does not name is told to no
// one.
//
// What it costs when this fails: a run hung at 0% CPU holds the machine's
// heavy slot for hours and nobody is told (#396), or a lead is told the same
// stall every round.
func TestJobStallNote(t *testing.T) {
	t.Parallel()
	roster := &formation.Formation{Agents: []formation.Agent{{Name: "builder-2", ReportsTo: "shop-lead"}}}
	progress := t0.Add(-45 * time.Minute)
	run := func(at time.Time, agent string) []spec.StalledSlot {
		return []spec.StalledSlot{{Holder: spec.SlotHolder{Slot: 0, Project: "acme", Agent: agent, Command: "npm run gates", Progress: at},
			Queue: "heavy-test", Quiet: t0.Sub(at), Waiting: 2}}
	}
	now := t0
	var posted []spec.InboxNote
	var to []string
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now },
		Post: func(_ paths.Dirs, _, agent string, n spec.InboxNote) error {
			posted, to = append(posted, n), append(to, agent)
			return nil
		}}
	round := func(runs []spec.StalledSlot) {
		t.Helper()
		if _, err := Round(context.Background(), "acme", SlotStallFindings(runs, roster.Agent), d); err != nil {
			t.Fatal(err)
		}
	}
	round(run(progress, "builder-2"))
	if len(posted) != 1 || to[0] != "shop-lead" {
		t.Fatalf("a stalled slot: %d notes to %v, want one to shop-lead", len(posted), to)
	}
	if b := posted[0].Text; !strings.Contains(b, "builder-2 slot stalled for 45m") || !strings.Contains(b, "heavy-test slot 0") || !strings.Contains(b, "2 wait behind it") {
		t.Errorf("the note says %q", b)
	}
	now = t0.Add(50 * time.Minute)
	round(run(progress, "builder-2"))
	if len(posted) != 1 {
		t.Errorf("a second round within the hour told it again: %d notes", len(posted))
	}
	round(run(t0.Add(10*time.Minute), "builder-2"))
	if len(posted) != 2 {
		t.Errorf("a run that worked again and stalled later was not told: %d notes", len(posted))
	}
	round(run(progress, "someone-else"))
	if len(posted) != 2 {
		t.Errorf("a holder the roster does not name was told: %d notes", len(posted))
	}
}
