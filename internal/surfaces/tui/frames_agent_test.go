package tui

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// An agent's screen is the agreed page's: who it is, what it asks and since
// when, the rows that reach it, and since when it runs.
//
// What it costs when this fails: a person answers an agent from a screen that
// says other than what the design was agreed on.
func TestAnAgentsScreenIsThePages(t *testing.T) {
	t.Parallel()
	w := pageBusy()
	up := time.Date(2026, 12, 10, 9, 12, 0, 0, time.Local)
	asked, full := w.At.Add(-31*time.Minute), 76
	src := &oneAgent{read: AgentRead{Fleet: "acme", Name: "hub", Kind: "orchestrator", Place: "leads every team",
		Status: StatusRunning, Wait: WaitPrompt, Question: "Merge drain 51 now? e2e proved it at 927b3916.", Ask: "hub|asked", Asked: &asked,
		Up: &up, Context: &full, Account: "work", In: "Superset", At: w.At, Read: true}}
	m := New(pageLook()).Reading(t.Context(), func(context.Context, bool) World { return w }).Opening(src).Acting(&visitingHand{}).OpenHere()
	m.Showing(w)
	m.fleet = "acme"
	m.openAgent("hub")
	m.Update(agentMsg{read: src.read})
	frame := pageDraws(m)
	uitest.Golden(t, "frame-3.3-80", frame)
	pageframe.Same(t, "3.3", frame)
}
