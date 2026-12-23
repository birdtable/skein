package plan

import (
	"context"
	"errors"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// mover is a runtime that approves n account moves in each home it is asked
// of, or fails with err, and records the homes.
type mover struct {
	spec.Runtime
	n     int
	err   error
	homes *[]string
}

func (m mover) ApproveMoves(_ context.Context, home string) (int, error) {
	*m.homes = append(*m.homes, home)
	return m.n, m.err
}

func (m mover) UnapprovedMoves(context.Context, string) int { return m.n }

// A start has the runtime approve the account moves of its home first, so
// an account switch on the machine holds none of its sessions at the
// account dialog, and the ledger line says how many. A failed approval is
// said and the start goes ahead; with approve_moves off in machine.toml it
// writes none, though trust_folders is on, and the plan says the dialog may
// appear.
//
// What it costs when this fails: every switch of account freezes the
// fleet's sessions until a person answers each.
func TestAStartApprovesItsHomesAccountMovesFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	p := Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "hub", Home: "work", Reason: "declared, not running"}}}
	run := func(m mover, off bool) (*applied, []Result) {
		x := &applied{l: fakelauncher.New()}
		d := x.deps()
		m.Runtime = d.Runtime
		d.Runtime, d.ApproveMoves = m, !off
		return x, Apply(ctx, p, agents, nil, d)
	}
	var homes []string
	x, res := run(mover{n: 2, homes: &homes}, false)
	if res[0].Err != "" || len(homes) != 1 || homes[0] != "work" || !strings.Contains(x.lines[0].Reason, "approved 2 account moves in work first") {
		t.Errorf("approved: %+v, homes %v, line %q", res, homes, x.lines[0].Reason)
	}
	x, res = run(mover{err: errors.New("is not the JSON Claude writes"), homes: &homes}, false)
	if res[0].Err != "" || len(x.l.Calls) == 0 || !strings.Contains(x.lines[0].Reason, "account moves were not approved") {
		t.Errorf("a failed approval refused the start or went unsaid: %+v, line %q", res, x.lines[0].Reason)
	}
	homes = nil
	if _, res = run(mover{n: 2, homes: &homes}, true); res[0].Err != "" || len(homes) != 0 {
		t.Errorf("approve_moves off approved moves: %v", homes)
	}
	if got := UnapprovedMoves(ctx, mover{n: 3, homes: &homes}, p, true); len(got) != 1 || !strings.Contains(got[0], "its start approves 3 moves") {
		t.Errorf("the plan's line: %q", got)
	}
	if got := UnapprovedMoves(ctx, mover{n: 3, homes: &homes}, p, false); len(got) != 1 || got[0] != MovesOffLine {
		t.Errorf("approve_moves off says: %q", got)
	}
}
