package cmd

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// Who a fleet's start brings up is what its own dry run plans, in --json: those
// it starts, those behind a lead, those with no room and those a note starts. A
// plan that failed, or whose starts wait for the Engine, says nothing.
//
// What it costs when this fails: the overview promises agents the start leaves
// down, or runs a start to find out.
func TestWhoAFleetsStartBringsUpIsItsDryRuns(t *testing.T) {
	t.Parallel()
	action := func(do, agent, reason string) string {
		return `{"do":"` + do + `","agent":"` + agent + `","reason":"` + reason + `"}`
	}
	answer := func(actions ...string) string {
		return `{"plan":{"project":"acme","actions":[` + strings.Join(actions, ",") + `]}}`
	}
	off := false
	for name, c := range map[string]struct {
		out  string
		want tui.Soon
		ok   bool
	}{
		"planned": {
			answer(action("start", "hub", "declared, not running"), action("resume", "steward", "paused"),
				action("wait", "e2e", "waits for its parent hub to be at its prompt"), action("queued", "web", "the cap is full"),
				action("leave", "ops", "on-demand: skein agent start starts it, or a note sent to it"), action("leave", "old", "its process exited")),
			tui.Soon{Now: []string{"hub", "steward"}, Resumes: []string{"steward"}, AtLogin: &off, Then: []tui.Behind{{Agent: "e2e", Lead: "hub"}}, Room: 1, Later: 1}, true,
		},
		"the Engine is not up": {answer(action("wait", "hub", "its start is checked once the Engine answers, which this command starts first")), tui.Soon{}, false},
		"refused":              {answer(action("refused", "hub", "the ledger is unread")), tui.Soon{}, false},
		"no plan":              {`{"fleet":"acme"}`, tui.Soon{}, false},
		"no answer":            {"", tui.Soon{}, false},
	} {
		var ran []string
		got, ok := planner(func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
			ran = args
			return c.out, "", 0, nil
		}, func(context.Context) (bool, error) { return false, nil })(t.Context(), "acme")
		if !ok {
			got.AtLogin = nil
		}
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v, not %+v, %v", name, got, ok, c.want, c.ok)
		}
		if want := []string{"fleet", "start", "--fleet", "acme", "--dry-run", "--json"}; !slices.Equal(ran, want) {
			t.Errorf("%s: it ran %q, not %q", name, ran, want)
		}
	}
}

// A fleet's run log of today is read whole and yesterday's is not, and one that
// can't be read says why.
//
// What it costs when this fails: the app shows another day's lines as today's.
func TestTheAppReadsTodaysRunLog(t *testing.T) {
	t.Parallel()
	f := &formation.Formation{Runs: &roster.Runs{Repo: "acme/fleet", Dir: "docs/runs"}}
	now := time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC)
	open := func(files map[string]string) func(*roster.Formation, roster.Runs) (spec.RunSource, error) {
		return func(*roster.Formation, roster.Runs) (spec.RunSource, error) { return runlog.Fake{Logs: files}, nil }
	}
	lines, why := dayLogOf(t.Context(), f, now, open(map[string]string{"docs/runs/2026-12-09.md": "old\n", "docs/runs/2026-12-10.md": "NOW (hub): at work\nNOW (e2e): idle\n"}))
	if want := []string{"NOW (hub): at work", "NOW (e2e): idle"}; !slices.Equal(lines, want) || why != "" {
		t.Errorf("today's log reads as %q (%s), not %q", lines, why, want)
	}
	if lines, why = dayLogOf(t.Context(), &formation.Formation{}, now, open(nil)); len(lines) != 0 || why == "" {
		t.Errorf("with no run log it reads as %q (%q)", lines, why)
	}
}
