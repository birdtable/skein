package statusread

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// gathered is in's members as Gather reads them from reads, every process
// alive: the session s-<name> is bound to the agent name.
func gathered(t *testing.T, in Input, reads []spec.SessionRead, hooks map[string]*contract.HookReading) observe.Gathered {
	t.Helper()
	bound := map[string]spec.Binding{}
	for _, rd := range reads {
		bound[rd.Record.SessionID] = spec.Binding{SessionID: rd.Record.SessionID}
	}
	r := observe.Roster{Project: "acme"}
	for _, m := range in.Members {
		r.Members = append(r.Members, observed.Member{Name: m.Name})
	}
	return observe.Gather(t.Context(), observe.Sources{
		Sessions: func(context.Context) ([]spec.SessionRead, []string, []string) { return reads, nil, nil },
		Alive:    func(int, string) spec.Tri { return spec.Yes },
		Binding: func(_ context.Context, _ paths.Dirs, _, agent string) (spec.Binding, error) {
			if b, ok := bound["s-"+agent]; ok {
				return b, nil
			}
			return spec.Binding{}, spec.ErrNoBinding
		},
		Ledger: func(context.Context) (func(string) (ran, clean spec.Tri), error) {
			return func(agent string) (ran, clean spec.Tri) { return ledger.Ended(in.Ledger.Lines, agent) }, nil
		},
		Stopped: func(context.Context) (map[string]bool, error) { return map[string]bool{}, nil },
		Hooks: func(context.Context, map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
			return hooks, nil
		},
	}, r)
}
