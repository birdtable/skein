package plan

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent with a bound session and a ledger that says nothing of it, as
// after an upgrade starts a new ledger, resumes its conversation, though the
// empty ledger makes it read as not started.
//
// What it costs when this fails: an upgrade starts every agent on a new
// conversation, and what each was doing is left behind.
func TestAnEmptyLedgerAndABindingResume(t *testing.T) {
	t.Parallel()
	w := World{Project: "acme", Agents: []Agent{agent("hub", "lead", "", "", 0, 0)}, Observed: map[string]Observed{
		"hub": {State: contract.NotStarted, Session: "s1", Conversation: spec.Yes}}}
	p := Make(context.Background(), w, guards(9), t0)
	if len(p.Actions) != 1 || p.Actions[0].Do != Resume {
		t.Errorf("planned %s, want hub resumed", actions(p))
	}
}
