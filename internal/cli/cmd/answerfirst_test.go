package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// countReading is an Engine that answers with one reading, or fails.
type countReading struct {
	ReadingRows
	got spec.EngineReading
	err error
}

func (c countReading) Reading(context.Context, string) (spec.EngineReading, error) {
	return c.got, c.err
}

// The count line says the fleet, the Engine's state and its agents counted,
// from the reading the Engine keeps: the fleet alone where it has none young
// enough, and why where it does not answer.
//
// What it costs when this fails: a fleet nobody could read shows as 0
// running, or a person acts on a fleet the command never named.
func TestACommandOpensOnTheFleetsCount(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReadings and the clock
	p := newProject(t, parkRoster)
	now := time.Date(2026, 12, 23, 2, 0, 0, 0, time.UTC)
	swap(t, &fleetNow, func() time.Time { return now })
	report, err := json.Marshal(StatusReport{Schema: 1, Project: "acme", Agents: []AgentStatus{ //nolint:forbidigo // the reading the Engine keeps, as its worker writes it
		{Name: "hub", State: "working"}, {Name: "builder", State: "waiting on you", Note: "permission prompt"}, {Name: "old", State: "exited"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	at := func(ago time.Duration) spec.EngineReading {
		return spec.EngineReading{At: now.Add(-ago), Report: report}
	}
	for _, c := range []struct {
		name string
		is   countReading
		want string
	}{
		{"young", countReading{got: at(time.Second)}, "acme   2 running (1 needs you) · 1 off\n\n"},
		{"older", countReading{got: at(40 * time.Second)}, "acme   2 running (1 needs you) · 1 off · read 40s ago\n\n"},
		{"too old", countReading{got: at(time.Hour)}, "acme\n\n"},
		{"none", countReading{got: spec.EngineReading{None: true}}, "acme\n\n"},
		{"down", countReading{err: spec.ErrEngineDown}, "acme   Engine down\n\n"},
		{"never started", countReading{err: spec.ErrEngineNeverRan}, "acme   Engine not started\n\n"},
		{"another version", countReading{err: spec.ErrDoorMismatch}, "acme   Engine: another version\n\n"},
		{"slow", countReading{err: errors.New("no answer")}, "acme   Engine unread\n\n"},
	} {
		swap(t, &EngineReadings, func(string) ReadingRows { return c.is })
		out, rows := capture(t, func() int { return AnswerFirst(t.Context(), envDirs(t), RosterAsk{File: p.file}, p.file) })
		if out != c.want || rows != 2 {
			t.Errorf("%s: the line reads %q in %d rows, want %q in 2", c.name, out, rows, c.want)
		}
	}
}

// A command that ends on an error of its line, or of the fleet's files, has no
// count line: the error is all it says.
//
// What it costs when this fails: a person who mistyped a name reads the fleet's
// line first, and the error under it.
func TestAnErrorHasNoCountLine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReadings
	p := newProject(t, parkRoster)
	swap(t, &EngineReadings, func(string) ReadingRows { return countReading{got: spec.EngineReading{None: true}} })
	opens := func(name string) string {
		out, _ := capture(t, func() int { return AnswerFirst(t.Context(), envDirs(t), RosterAsk{File: p.file, Names: name}, p.file) })
		return out
	}
	for name, want := range map[string]string{
		"": "acme\n\n", "builder": "acme\n\n", "builder-1": "",
	} {
		if got := opens(name); got != want {
			t.Errorf("a command on %q opens on %q, want %q", name, got, want)
		}
	}
	agents := filepath.Join(filepath.Dir(p.file), "agents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "nobody.toml"), []byte("effort = \"high\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := opens(""); got != "" {
		t.Errorf("a fleet with a file that does not load opens on %q", got)
	}
}

// A fleet with every agent off opens on nothing running and an Engine up, at
// the right, and fleet show is one more line: how many it has and the start.
// One queued, or one unread, is not at rest.
//
// What it costs when this fails: a fleet at rest reads as one that is broken,
// or one nobody could read as at rest (R5).
func TestAFleetAtRestSaysHowToStartIt(t *testing.T) { //nolint:paralleltest // serial: golden and captured output
	rests := restingLine("rules", 0)
	if got := "rules   " + rests; len(got) != restingWide || !strings.HasPrefix(got, "rules   nothing running   ") || !strings.HasSuffix(got, "   Engine up") {
		t.Errorf("the line is %q, %d cells", got, len(got))
	}
	if got := restingLine("rules", 40); len("rules   "+got) != 40 {
		t.Errorf("on 40 cells it is %q", got)
	}
	if got := restingLine("rules", 10); got != "nothing running   Engine up" {
		t.Errorf("on 10 cells it is %q", got)
	}
	agents := []AgentStatus{{Name: "hub", State: "off", Team: "a"}, {Name: "one", State: "off", Team: "a"}, {Name: "two", State: "off", Team: "b"}}
	if got, want := restingFleet("rules", agents), "3 agents in 2 teams. Start them: skein fleet start rules"; got != want {
		t.Errorf("it says %q, want %q", got, want)
	}
	if got, want := restingFleet("rules", []AgentStatus{{Name: "hub"}}), "1 agent. Start them: skein fleet start rules"; got != want {
		t.Errorf("with no team it says %q, want %q", got, want)
	}
	for c, want := range map[contract.Count]bool{
		{Off: 3}: true, {}: false, {Off: 3, Running: 1}: false, {Off: 3, Queued: 1}: false,
		{Off: 3, Down: 1}: false, {Off: 3, Unread: 1}: false, {Off: 3, NeedsYou: 1}: false,
	} {
		if atRest(c) != want {
			t.Errorf("%+v is at rest: %v, want %v", c, !want, want)
		}
	}
	golden(t, "screen-fleet-resting.txt", "rules   "+rests+"\npicked by --fleet · this folder's fleet is acme\n\n"+restingFleet("rules", agents)+"\n")
}

// Under the count line, what picked the fleet and this folder's own, only
// where the folder did not pick it.
//
// What it costs when this fails: a person in one fleet's folder acts on
// another, named by a variable they forgot, and is not told.
func TestTheCountLineSaysWhatPickedAnotherFleet(t *testing.T) {
	for _, v := range []string{"SKEIN_FILE", "SKEIN_FLEET", "SKEIN_PROJECT"} {
		t.Setenv(v, "")
	}
	roster := func(name string) string {
		file := filepath.Join(isolate.TempDir(t), rosterHere)
		if err := os.WriteFile(file, []byte(strings.Replace(parkRoster, "acme", name, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	acme, zeta, empty := roster("acme"), roster("zeta"), isolate.TempDir(t)
	picked := func(in string, ask RosterAsk, file, project string) string {
		t.Chdir(in)
		return pickedLine(envDirs(t), ask, file, project)
	}
	here := RosterAsk{File: rosterHere}
	flag := RosterAsk{File: rosterHere, Project: "zeta"}
	for _, c := range []struct{ got, want string }{
		{picked(filepath.Dir(acme), here, rosterHere, "acme"), ""},
		{picked(filepath.Dir(acme), flag, zeta, "zeta"), "picked by --fleet · this folder's fleet is acme"},
		{picked(filepath.Dir(zeta), flag, zeta, "zeta"), ""},
		{picked(empty, flag, zeta, "zeta"), "picked by --fleet · this folder has no fleet"},
		{picked(filepath.Dir(acme), RosterAsk{File: zeta, FileSet: true}, zeta, "zeta"), "picked by --file · this folder's fleet is acme"},
		{picked(empty, here, zeta, "zeta"), ""}, // the only one registered: ResolveRoster says it
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	t.Setenv("SKEIN_FLEET", "zeta")
	if got := picked(filepath.Dir(acme), here, zeta, "zeta"); got != "picked by SKEIN_FLEET · this folder's fleet is acme" {
		t.Errorf("by the variable: %q", got)
	}
}
