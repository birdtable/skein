package forgecalls_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// events is a Source: what it read, what it could not, and the span and
// kind it was asked for.
type events struct {
	read  spec.SpoolRead
	err   error
	asked *[]string
}

func (s events) OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error) {
	if s.asked != nil {
		*s.asked = append(*s.asked, project+" "+kind+" "+from.Format(time.TimeOnly)+"-"+to.Format(time.TimeOnly))
	}
	return s.read, s.err
}

// call is agent's call of api at at, a forge.call event as the shim writes it.
func call(agent, api string, at time.Time, write bool) spec.SpoolEvent {
	return spec.SpoolEvent{Project: "acme", Agent: agent, TS: at, Kind: event.ForgeCall, Src: event.SrcForge,
		Data: map[string]any{event.KeyForgeAPI: api, event.KeyForgeWrite: write}}
}

// The spenders are the hour's forge.call events of the project, as the
// source reads them (the spool's lines with skein-engine's rows beside
// them), counted by agent: REST and GraphQL apart, the writes among them,
// most calls first, then by agent, at most n. A call before the hour, a
// person's, one of an API skein does not meter, and an event of another
// kind are not counted. A day the source could not read is an error beside
// the counts it did read.
//
// What it costs when this fails: status names the wrong agent as the one
// spending the forge's quota, or an agent is refused its share for calls
// it did not make.
func TestTheSpendersAreTheHoursCallsCountedByAgent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	refused := call("builder-2", spec.ForgeREST, now.Add(-time.Minute), false)
	refused.Kind = event.GuardDecision
	var asked []string
	src := events{asked: &asked, read: spec.SpoolRead{Events: []spec.SpoolEvent{
		call("builder-2", spec.ForgeREST, now.Add(-2*time.Hour), false), // before the hour
		call("builder-2", spec.ForgeREST, now.Add(-50*time.Minute), true),
		call("builder-2", spec.ForgeREST, now.Add(-20*time.Minute), false),
		call("builder-2", spec.ForgeGraphQL, now.Add(-time.Minute), false),
		call("reviewer", spec.ForgeREST, now.Add(-30*time.Minute), false),
		call("hub", spec.ForgeGraphQL, now.Add(-10*time.Minute), true),
		call("", spec.ForgeREST, now.Add(-5*time.Minute), false), // a person's
		call("hub", "soap", now.Add(-5*time.Minute), false),      // not metered
		refused,
	}}}
	got, err := forgecalls.Spenders(src, "acme", now, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []forgecalls.Spend{
		{Project: "acme", Agent: "builder-2", REST: 2, GraphQL: 1, Write: 1},
		{Project: "acme", Agent: "hub", GraphQL: 1, Write: 1},
		{Project: "acme", Agent: "reviewer", REST: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("spenders = %+v, want %+v", got, want)
	}
	if !slices.Equal(asked, []string{"acme forge.call 11:00:00-12:00:00"}) {
		t.Errorf("asked for %q, want the hour's forge.call events of acme", asked)
	}
	if top, _ := forgecalls.Spenders(src, "acme", now, 1); len(top) != 1 || top[0].Agent != "builder-2" {
		t.Errorf("the top one = %+v, want builder-2", top)
	}

	src.read.Unread = []string{"the spool's 2026-12-06: permission denied"}
	got, err = forgecalls.Spenders(src, "acme", now, 0)
	if err == nil || !strings.Contains(err.Error(), "permission denied") || len(got) != 3 {
		t.Errorf("a day unread: %d spenders, %v; want the counts read and the day named", len(got), err)
	}
	if _, err := forgecalls.Spenders(events{err: errors.New("no state folder")}, "acme", now, 0); err == nil {
		t.Error("a source that failed gave no error")
	}
}

// perProject is a Source that reads each project's own events, and fails for
// one it holds none of.
type perProject map[string][]spec.SpoolEvent

func (s perProject) OfKind(project, _ string, _, _ time.Time) (spec.SpoolRead, error) {
	if e, ok := s[project]; ok {
		return spec.SpoolRead{Events: e}, nil
	}
	return spec.SpoolRead{}, errors.New("no answer")
}

// Every fleet's calls of the hour are counted together, what made something
// apart from what only wrote, and a fleet not read is named beside the count.
//
// What it costs when this fails: a login whose comments GitHub refuses shows
// room in every count skein gives.
func TestTheFleetsCreatesAreCountedTogether(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	made := func(agent, api string) spec.SpoolEvent {
		e := call(agent, api, now.Add(-time.Minute), true)
		e.Data[event.KeyForgeCreate] = true
		return e
	}
	src := perProject{
		"acme": {made("hub", spec.ForgeGraphQL), call("hub", spec.ForgeREST, now.Add(-time.Minute), true), call("hub", spec.ForgeREST, now.Add(-2*time.Minute), false)},
		"tidy": {made("lead", spec.ForgeREST)},
	}
	got, unread := forgecalls.Fleets(src, []string{"acme", "tidy", "shop"}, now)
	if want := (forgecalls.Spend{REST: 3, GraphQL: 1, Write: 3, Create: 2}); got != want {
		t.Errorf("the fleets' calls = %+v, want %+v", got, want)
	}
	if !slices.Equal(unread, []string{"shop: no answer"}) {
		t.Errorf("unread = %q, want shop named", unread)
	}
}
