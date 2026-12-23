package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// skein fleet usage's text: a line an agent with its ceiling, none where unset and
// unread tokens as unread, never 0; the week's kinds name an unclassed tool,
// and a cache share no call was read for is unread.
//
// What it costs when this fails: the table prints a 0 for tokens nobody
// read, or a blank where the ceiling is none.
func TestUsageTextSaysNoneAndUnread(t *testing.T) {
	t.Parallel()
	half := 0.5
	r := usage.Report{Project: "acme", Day: "24h", Week: "7d",
		Rows: []usage.Row{
			{Agent: "builder-2", Kind: "builder", Day: &usage.Tokens{Tokens: 435}, Week: &usage.Tokens{Tokens: 1665, UnreadCalls: 1}, Ceiling: usage.Ceiling{Tokens: 300_000, Set: true}, Verdict: "ok"},
			{Agent: "hub", Kind: "orchestrator", Account: "work", Verdict: "ok"},
		},
		Kinds: []spec.KindTokens{{Agent: "builder-2", Kind: "unclassed", Tool: "Read", Actions: 1, Out: 30, In: 130}},
		Cache: []spec.CacheUse{{Agent: "builder-2", Model: "m-a", Calls: 7, Efficiency: &half}, {Agent: "hub", Model: "m-a", Calls: 1, UnreadCalls: 1}},
	}
	var b strings.Builder
	if err := UsageText(&b, r); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{
		"acme: tokens over the last 24h and 7d, cache reads left out",
		"builder-2  builder       -        435     1665 (1 unread)  300000   ok",
		"hub        orchestrator  work     unread  unread           none     ok",
		"builder-2  unclassed (Read)  1        30   130",
		"builder-2  m-a    7      50%               not recorded",
		"hub        m-a    1      unread, 1 unread",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no line %q in\n%s", want, got)
		}
	}
}
