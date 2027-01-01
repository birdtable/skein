package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// usageRows is a skein-engine's read of tokens of the test's own.
type usageRows struct{ got spec.FleetUsage }

func (u usageRows) Usage(context.Context, spec.UsageAsk) (spec.FleetUsage, error) { return u.got, nil }

// An agent whose tokens over the day window are past its ceiling, and an
// open item past warn_at of its per_item, are each a line in status, its
// --json too, and in the morning report; an agent under its ceiling is no
// line, and nothing is stopped: the exit is 0. A fleet not on the Engine's
// list reads no budget and says nothing of one.
//
// What it costs when this fails: a builder spends twice its ceiling in a
// night and neither status nor the report says so.
func TestUsagePastCeilingWarnsInStatusAndReport(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineUsage
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), "[agents]", "[budgets]\nper_run = { tokens = 1_000 }\nper_item = { tokens = 500 }\n\n[agents]", 1))
	out, code := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file}) })
	if code != 0 || strings.Contains(out, "budget") {
		t.Errorf("a fleet not on the Engine's list: exit %d\n%s", code, out)
	}
	u := usageRows{got: spec.FleetUsage{
		Agents: []spec.AgentTokens{{Agent: "builder", Day: 1_200, Week: 3_000}, {Agent: "hub", Day: 100, Week: 100}},
		Items:  []spec.ItemTokens{{Agent: "builder", Item: "me/acme#4", Tokens: 450}},
	}}
	swap(t, &EngineUsage, func(string) spec.EngineUsage { return u })
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	past := "builder's tokens over the last 24h are past the budget: 1200 of 1000, 120%"
	item := "builder on me/acme#4 is past the warning at 80%: 450 of 500, 90% of its item budget"

	out, code = capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file}) })
	if code != 0 {
		t.Fatalf("status: exit %d\n%s", code, out)
	}
	says(t, "status", out, past)
	says(t, "status", out, item)
	if strings.Contains(out, "hub's tokens") {
		t.Errorf("status warns of hub, under its ceiling:\n%s", out)
	}

	out, code = capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file, JSON: true}) })
	var r struct{ Budgets []string }
	if code != 0 || json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &r) != nil || len(r.Budgets) != 2 {
		t.Errorf("status --json: exit %d, budgets %q\n%s", code, r.Budgets, out)
	}

	out, code = capture(t, func() int { return MorningReport(envDirs(t), ReportOptions{File: p.file, Since: "12h"}) })
	if code != 0 {
		t.Fatalf("report: exit %d\n%s", code, out)
	}
	says(t, "the report", out, "## Budgets")
	says(t, "the report", out, past)
	says(t, "the report", out, item)
}

// countedRows is a skein-engine's read that counts how often it is asked.
type countedRows struct{ asked *int }

func (u countedRows) Usage(context.Context, spec.UsageAsk) (spec.FleetUsage, error) {
	*u.asked++
	return spec.FleetUsage{}, nil
}

// A worker's rounds ask the Engine for the usage behind a budget once a
// minute, and hold what the last read said between; a fleet that sets no
// budget asks it never.
//
// What it costs when this fails: every round of every fleet, about each 20 to
// 30 seconds, asks the Engine for a read of a month of calls.
func TestARoundAsksForUsageOnceAMinuteAndOnlyForABudget(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineUsage and the clock
	budgeted := strings.Replace(fmt.Sprintf(twoAgents, 2), "[agents]", "[budgets]\nper_run = { tokens = 1_000 }\n\n[agents]", 1)
	for name, c := range map[string]struct {
		roster string
		asked  int
	}{"a budget": {budgeted, 2}, "no budget": {fmt.Sprintf(twoAgents, 2), 0}} {
		p := newProject(t, c.roster)
		var asked int
		swap(t, &EngineUsage, func(string) spec.EngineUsage { return countedRows{&asked} })
		if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
			t.Fatal(err)
		}
		fl, code := openFleet(envDirs(t), p.file)
		if fl == nil {
			t.Fatal(code)
		}
		now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
		swap(t, &fleetNow, func() time.Time { return now })
		for _, after := range []time.Duration{0, 21 * time.Second, 40 * time.Second, 61 * time.Second} {
			now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC).Add(after)
			fl.readBudgets(t.Context(), &StatusReport{Project: "acme"})
		}
		if asked != c.asked {
			t.Errorf("%s: four rounds in 61 s asked the Engine %d times, want %d", name, asked, c.asked)
		}
	}
}

// A round reads the roster again and keeps what the last read said of the
// budgets while no file of the roster moved; a changed one is read at once.
//
// What it costs when this fails: every round reads and parses the budgets of
// every kind again, or a budget just set is not warned of for a minute.
func TestARoundKeepsTheBudgetsUntilTheRosterChanges(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineUsage and the clock
	budgeted := strings.Replace(fmt.Sprintf(twoAgents, 2), "[agents]", "[budgets]\nper_run = { tokens = 1_000 }\n\n[agents]", 1)
	p := newProject(t, budgeted)
	var asked int
	swap(t, &EngineUsage, func(string) spec.EngineUsage { return countedRows{&asked} })
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	swap(t, &fleetNow, func() time.Time { return now })
	// A file or folder changed within the settle window is read at each load.
	then := time.Now().Add(-time.Hour)
	for _, root := range []string{filepath.Dir(p.file), envDirs(t).Config} {
		err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			return os.Chtimes(path, then, then)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	round := func() {
		fl = reread(t.Context(), fl)
		fl.readBudgets(t.Context(), &StatusReport{Project: "acme"})
	}
	round()
	round()
	round()
	if asked != 1 {
		t.Errorf("three rounds over an unchanged roster read the budgets %d times, want once", asked)
	}
	if err := os.WriteFile(p.file, []byte(strings.Replace(budgeted, "1_000", "2_000", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	round()
	if asked != 2 {
		t.Errorf("a round after the roster changed left the budgets read %d times, want 2", asked)
	}
}

// countedLaunches is the test's launches, counting the instance rows asked.
type countedLaunches struct {
	spec.LaunchRows
	asked map[string]int
}

func (c countedLaunches) Instance(ctx context.Context, project, name string) (spec.Instance, bool, error) {
	c.asked[name]++
	return c.LaunchRows.Instance(ctx, project, name)
}

// A round's budget findings ask the Engine for an instance's row once an
// agent, and only for a throwaway's name the roster names no lead for: a
// roster agent's items, however many, ask nothing.
//
// What it costs when this fails: every open item of every agent, each round of
// each fleet, is a call to the Engine and an edge row in the machine's
// database, about 465,000 an hour on a fleet of fifty.
func TestBudgetFindingsAskForAnInstanceOnceAndOnlyForAThrowaway(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLaunches
	d := envDirs(t)
	rows := countedLaunches{LaunchRows: EngineLaunches(d.State), asked: map[string]int{}}
	if err := rows.PutInstance(t.Context(), spec.Instance{Project: "acme", Name: "builder-1a2b", Kind: "builder", Parent: "hub", At: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	swap(t, &EngineLaunches, func(string) spec.LaunchRows { return rows })
	var st StatusReport
	st.dirs, st.Project = d, "acme"
	for _, it := range []struct{ agent, lead string }{
		{"hub", ""}, {"hub", ""}, {"builder-2", "hub"}, {"builder-2", "hub"},
		{"builder-1a2b", ""}, {"builder-1a2b", ""}, {"builder-1a2b", ""},
	} {
		st.usage.Items = append(st.usage.Items, usage.Item{Agent: it.agent, Lead: it.lead, Item: "me/acme#4"})
	}
	budgetFindings(t.Context(), st)
	if want := map[string]int{"builder-1a2b": 1}; fmt.Sprint(rows.asked) != fmt.Sprint(want) {
		t.Errorf("one round asked the Engine for instances %v, want %v", rows.asked, want)
	}
}
