//go:build cgo

package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// skein fleet usage's read over the ticket data set: each agent's tokens are its
// sessions' and subagents' tokens_in, tokens_out and cache_write, over the
// day and over the week; the hub's call whose tokens_in was not read is
// counted unread and adds nothing; a session no agent claims is no row. The
// tokens by kind and the cache's share are the views' rows over the week's
// calls alone: narrowed, a call before the window is not counted. Each
// agent's tokens on an open item are every call call_ticket_v gives it, and
// a merged item is not open.
//
// What it costs when this fails: skein fleet usage shows a day's tokens with a
// call left unread as 0, or the cache's share over calls outside the week.
func TestUsageReadsTheDayAndTheWeek(t *testing.T) {
	t.Parallel()
	db := viewDB(t, workViews)
	to := time.UnixMilli(1795141200000)
	day := to.Add(-2 * time.Hour)
	got, err := usageOf(t.Context(), db, spec.UsageAsk{Project: "acme", Day: day, Week: to.Add(-7 * 24 * time.Hour), To: to})
	if err != nil {
		t.Fatal(err)
	}
	wantAgents := []spec.AgentTokens{
		{Agent: "builder-2", Day: 435, Week: 1665},
		{Agent: "hub", Day: 44, DayUnread: 1, Week: 64, WeekUnread: 1},
	}
	if !reflect.DeepEqual(got.Agents, wantAgents) {
		t.Errorf("agents:\n%+v\nwant\n%+v", got.Agents, wantAgents)
	}
	wantKinds := []spec.KindTokens{
		{Agent: "builder-2", Kind: "reply", Actions: 6, Out: 107, In: 556},
		{Agent: "builder-2", Kind: "spawn", Actions: 2, Out: 67, In: 120},
		{Agent: "builder-2", Kind: "unclassed", Tool: "Read", Actions: 1, Out: 30, In: 130},
		{Agent: "hub", Kind: "reply", Actions: 3, Out: 22, In: 0, InUnread: 1},
	}
	if !reflect.DeepEqual(got.Kinds, wantKinds) {
		t.Errorf("kinds, as kind_tokens_v's golden for acme:\n%+v\nwant\n%+v", got.Kinds, wantKinds)
	}
	type cache struct {
		agent, model   string
		calls, unread  int64
		eff            string
		differs, isSet bool
	}
	var gotCache []cache
	for _, c := range got.Cache {
		e := "nil"
		if c.Efficiency != nil {
			e = time.Duration(*c.Efficiency * 1e9).String()
		}
		row := cache{agent: c.Agent, model: c.Model, calls: c.Calls, unread: c.UnreadCalls, eff: e}
		if c.ModelDiffers != nil {
			row.differs, row.isSet = *c.ModelDiffers, true
		}
		gotCache = append(gotCache, row)
	}
	wantCache := []cache{
		{"builder-2", "m-a", 7, 0, "908.045977ms", false, true},
		{"builder-2", "m-b", 1, 0, "0s", false, false},
		{"builder-2", "m-z", 1, 0, "750ms", true, true},
		{"hub", "m-a", 3, 1, "500ms", false, false},
	}
	if !reflect.DeepEqual(gotCache, wantCache) {
		t.Errorf("cache, as cache_efficiency_v's golden for acme:\n%+v\nwant\n%+v", gotCache, wantCache)
	}

	wantItems := []spec.ItemTokens{
		{Agent: "builder-2", Item: "acme/acme#4", Tokens: 201},
		{Agent: "builder-2", Item: "acme/acme#7", Tokens: 12},
		{Agent: "hub", Item: "acme/acme#5", Tokens: 64, UnreadCalls: 1},
	}
	if !reflect.DeepEqual(got.Items, wantItems) {
		t.Errorf("open items, acme#1 merged and left out:\n%+v\nwant\n%+v", got.Items, wantItems)
	}

	narrow, err := usageOf(t.Context(), db, spec.UsageAsk{Project: "acme", Day: day, Week: day, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if narrow.Agents[0].Week != 435 || narrow.Cache[0].Calls != 5 {
		t.Errorf("a week from the day's start counts the day's calls alone: %+v, %+v", narrow.Agents[0], narrow.Cache[0])
	}
	none, err := usageOf(t.Context(), db, spec.UsageAsk{Project: "other", Day: day, Week: day, To: to})
	if err != nil || none.Agents == nil || len(none.Agents)+len(none.Kinds)+len(none.Cache)+len(none.Items) != 0 {
		t.Errorf("a fleet with no rows is empty lists: %+v, %v", none, err)
	}
}
