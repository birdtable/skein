package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// With Claude's own list unread, an agent whose record's process is gone may
// run in a session the list would have named: it is unknown for the list, and
// no longer gone (R5).
//
// What it costs when this fails: the Engine stops under a session nobody
// could see.
func TestAnUnreadListLeavesNobodyGone(t *testing.T) {
	t.Parallel()
	r := StatusReport{Agents: []AgentStatus{{Name: "hub", State: string(contract.Unknown), Why: "its last session has ended", gone: true}}}
	blind(&r, []string{"work: list: exit 1"})
	if a := r.Agents[0]; a.gone || a.State != string(contract.Unknown) || !strings.Contains(a.Why, "work: list: exit 1") {
		t.Errorf("%s, why %q, gone %v", a.State, a.Why, a.gone)
	}
}
