package watch

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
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
		Post: func(_ context.Context, _ paths.Dirs, _, agent string, n spec.InboxNote) error {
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

// A red run kept as load-suspect is told to its agent and its lead, once as
// the run's end dates it; a green one, a run past the window and an agent
// the roster does not name are told to no one.
func TestALoadSuspectRunIsToldToItsAgentAndLead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	end, old := now.Add(-time.Minute), now.Add(-3*time.Hour)
	red, green, mean := 1, 0, 62.0
	run := func(agent string, ended time.Time, exit int, suspect bool) spec.JobRun {
		return spec.JobRun{Job: "check", Agent: agent, EndedAt: &ended, Exit: &exit, LoadMean: &mean, LoadSuspect: suspect}
	}
	roster := func(name string) (formation.Agent, bool) {
		if name == "builder-2" {
			return formation.Agent{Name: name, ReportsTo: "lead-1"}, true
		}
		return formation.Agent{}, false
	}
	got := LoadSuspectFindings([]spec.JobRun{
		run("builder-2", end, red, true), run("builder-2", end, green, false), run("builder-2", old, red, true), run("stranger", end, red, true),
	}, roster, time.Time{}, now)
	if len(got) != 1 || got[0].Agent != "builder-2" || got[0].Lead != "lead-1" || got[0].Kind != LoadSuspect || !got[0].Since.Equal(end) ||
		!strings.Contains(got[0].Detail, "mean load 62") || !strings.Contains(got[0].Detail, "rerun alone") {
		t.Errorf("findings %+v", got)
	}
}

// An agent's red runs under load are one note, with their count, their span
// and the latest run; a run that ended over 15 minutes ago, or before the
// fleet's loop began, is in none.
func TestAnAgentsRedRunsUnderLoadAreOneNote(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	exit, mean := 2, 17.0
	var runs []spec.JobRun
	for i := range 100 {
		end := now.Add(-time.Duration(i) * time.Minute)
		runs = append(runs, spec.JobRun{Job: "check", Command: fmt.Sprintf("go test ./p%d", i), Tree: "0123456789abcdef",
			Agent: "builder-2", EndedAt: &end, Exit: &exit, LoadMean: &mean, LoadSuspect: true})
	}
	roster := func(name string) (formation.Agent, bool) {
		return formation.Agent{Name: name, ReportsTo: "lead-1"}, true
	}

	got := LoadSuspectFindings(runs, roster, time.Time{}, now)
	if len(got) != 1 || !got[0].Since.Equal(now) || got[0].Lead != "lead-1" {
		t.Fatalf("want one finding dated by the latest run: %d findings", len(got))
	}
	for _, want := range []string{"15 red runs", "19:46Z", "20:00Z", "check", "go test ./p0", "tree 0123456", "exit 2", "mean load 17"} {
		if !strings.Contains(got[0].Detail, want) {
			t.Errorf("the note has no %q: %s", want, got[0].Detail)
		}
	}
	if after := LoadSuspectFindings(runs, roster, now.Add(time.Second), now.Add(time.Minute)); len(after) != 0 {
		t.Errorf("runs from before the loop began are told: %+v", after)
	}
}

// A round tells a lead of its reports' red runs under load in one note: how
// many, by how many, their span and the latest one. Another lead has its own.
func TestALeadIsToldOfItsReportsRedRunsInOneNote(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	exit, mean := 2, 17.0
	var runs []spec.JobRun
	for i, agent := range []string{"builder-1", "builder-2", "builder-3", "fixer-1", "builder-2"} {
		end := now.Add(-time.Duration(5-i) * time.Minute)
		runs = append(runs, spec.JobRun{Job: "check", Agent: agent, EndedAt: &end, Exit: &exit, LoadMean: &mean, LoadSuspect: true})
	}
	roster := func(name string) (formation.Agent, bool) {
		lead, _, _ := strings.Cut(name, "-")
		return formation.Agent{Name: name, ReportsTo: lead + "-lead"}, true
	}
	posted := map[string][]string{}
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now },
		Post: func(_ context.Context, _ paths.Dirs, _, to string, n spec.InboxNote) error {
			posted[to] = append(posted[to], n.Text)
			return nil
		}}
	for range 2 {
		if _, err := Round(t.Context(), "acme", LoadSuspectFindings(runs, roster, time.Time{}, now), d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 2 || len(posted["builder-lead"]) != 1 || len(posted["fixer-lead"]) != 1 {
		t.Fatalf("want one note a lead: %q", posted)
	}
	for _, want := range []string{"builder-2", "4 red runs by 3 agents", "19:55Z", "19:59Z", "check exit 2 at mean load 17"} {
		if !strings.Contains(posted["builder-lead"][0], want) {
			t.Errorf("the note has no %q: %s", want, posted["builder-lead"][0])
		}
	}
}
