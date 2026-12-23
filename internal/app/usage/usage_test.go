package usage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// usage --resources answers that it is not built, as a typed value naming
// the command.
//
// What it costs when this fails: skein fleet usage --resources prints an empty
// table and exits 0, and a person reads it as nothing used.
func TestResourcesSaysItIsNotBuilt(t *testing.T) {
	t.Parallel()
	var nb *NotBuiltError
	if err := Resources(context.Background()); !errors.As(err, &nb) || nb.Command != "fleet usage --resources" || err.Error() != "fleet usage --resources is not built" {
		t.Errorf("%v", err)
	}
}

// engine answers with the rows it holds, and remembers what it was asked.
type engine struct {
	got  spec.FleetUsage
	err  error
	asks []spec.UsageAsk
}

func (e *engine) Usage(_ context.Context, q spec.UsageAsk) (spec.FleetUsage, error) {
	e.asks = append(e.asks, q)
	return e.got, e.err
}

// The ceiling column is each agent's per_run: its kind file's over the
// project's, none where no file sets one, never 0. The day's tokens are held
// to it: from warn_at a warning, and an agent with no ceiling is ok. An
// instance of a declared kind, named as run names one, takes its kind's
// ceiling; any other name the engine's rows give is a session skein did not
// start, its tokens shown with no ceiling and the verdict none. The windows
// asked are [budgets]' own.
//
// What it costs when this fails: skein fleet usage shows a ceiling of 0 for an
// agent nobody budgeted and calls it past, misses an instance that spent
// all night, or holds a session it never started to a budget.
func TestCeilingColumn(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{
		"skein.toml":            roster + "\n[budgets]\nwarn_at = 75\nday_window = \"12h\"\n",
		"kinds/builder.toml":    "budget = { per_run = { tokens = 300_000 } }\n",
		"kinds/orchestrator.md": "x\n",
	})
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	e := &engine{got: spec.FleetUsage{Agents: []spec.AgentTokens{
		{Agent: "builder-2", Day: 240_000, Week: 900_000},
		{Agent: "builder-3", Day: 5, Week: 5},
		{Agent: "builder-a1b2", Day: 300_000, Week: 300_000},
		{Agent: "hub", Day: 10, DayUnread: 0, Week: 20, WeekUnread: 1},
	}}}
	r := Usage(context.Background(), Ask{Tree: tr, Engine: e, Now: now})
	if len(e.asks) != 1 || !e.asks[0].Day.Equal(now.Add(-12*time.Hour)) || !e.asks[0].Week.Equal(now.Add(-7*24*time.Hour)) || e.asks[0].Project != "acme" {
		t.Errorf("asked %+v", e.asks)
	}
	if r.Day != "12h" || r.Week != "7d" || r.Unread != "" {
		t.Errorf("windows %q %q, unread %q", r.Day, r.Week, r.Unread)
	}
	got := map[string]Row{}
	for _, row := range r.Rows {
		got[row.Agent] = row
	}
	if b := got["builder-2"]; b.Ceiling.String() != "300000" || b.Kind != "builder" || b.Verdict != "warn" || b.Day.Tokens != 240_000 || b.Week.Tokens != 900_000 {
		t.Errorf("builder-2, at 80%% of its kind's ceiling with warn_at 75: %+v", b)
	}
	if h := got["hub"]; h.Ceiling.String() != "none" || h.Ceiling.Set || h.Verdict != "ok" || h.Week.UnreadCalls != 1 {
		t.Errorf("hub, with no ceiling: %+v", h)
	}
	if b := got["builder-3"]; b.Ceiling.String() != "none" || b.Kind != "" || b.Day.Tokens != 5 || b.Verdict != "none" || b.Skeins {
		t.Errorf("builder-3, a session skein did not start: %+v", b)
	}
	if b := got["builder-a1b2"]; b.Ceiling.String() != "300000" || b.Kind != "builder" || b.Verdict != "past" || !b.Skeins {
		t.Errorf("builder-a1b2, an instance of builder: %+v", b)
	}
	if len(r.Rows) != 4 || r.Rows[0].Agent != "builder-2" {
		t.Errorf("rows by name: %+v", r.Rows)
	}
}

// With the engine's rows unread every agent's tokens are unread, nil and
// never 0, and an agent with a ceiling is unread, not ok; the reason is the
// report's. A day with a call left unread is unread against its ceiling.
//
// What it costs when this fails: with skein-engine down, skein fleet usage shows
// every agent at 0 and well under its ceiling.
func TestUsageUnreadIsNeverZero(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{
		"skein.toml":            roster + "\n[budgets]\nper_run = { tokens = 1_000 }\n",
		"kinds/builder.toml":    "",
		"kinds/orchestrator.md": "x\n",
	})
	for _, e := range []*engine{nil, {err: spec.ErrEngineDown}} {
		a := Ask{Tree: tr, Now: time.Now()}
		if e != nil {
			a.Engine = e
		}
		r := Usage(context.Background(), a)
		if r.Unread == "" || len(r.Rows) != 2 {
			t.Fatalf("%+v", r)
		}
		for _, row := range r.Rows {
			if row.Day != nil || row.Week != nil || row.Verdict != "unread" || row.Ceiling.String() != "1000" {
				t.Errorf("%s: %+v", row.Agent, row)
			}
		}
	}
	e := &engine{got: spec.FleetUsage{Agents: []spec.AgentTokens{{Agent: "hub", Day: 10, DayUnread: 2, Week: 10, WeekUnread: 2}}}}
	r := Usage(context.Background(), Ask{Tree: tr, Engine: e, Now: time.Now()})
	for _, row := range r.Rows {
		switch row.Agent {
		case "hub":
			if row.Verdict != "unread" || !strings.Contains(row.Reason, "2 of the day's calls were not read") {
				t.Errorf("hub, with two calls unread: %+v", row)
			}
		case "builder-2":
			if row.Day == nil || row.Day.Tokens != 0 || row.Verdict != "ok" {
				t.Errorf("builder-2, read and with no call in the week: %+v", row)
			}
		}
	}
}
