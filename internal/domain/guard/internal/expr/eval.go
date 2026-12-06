package expr

import (
	"errors"
	"fmt"
	"strings"
)

// CostLimit is the most an evaluation may cost, in cel-go's units: about
// one a step. A rule's when reads one call, so a few thousand steps is
// plenty, and one that needs more is looping over its input.
const CostLimit = 10_000

// ErrCost is an evaluation stopped at the cost limit.
var ErrCost = errors.New("the expression is over its cost limit")

// A Call is what an expression reads: the call a rule is asked about.
type Call struct {
	Tool   string
	Argv   []string
	Target string
	Agent  string
	Kind   string
	State  string
}

// Eval is whether p holds for c. An evaluation over the cost limit is
// ErrCost, and any other failure an error: neither is a yes or a no, so the
// rule's mode decides.
func (p *Program) Eval(c Call) (bool, error) {
	argv := c.Argv
	if argv == nil {
		argv = []string{}
	}
	out, _, err := p.prg.Eval(map[string]any{
		VarTool: c.Tool, VarArgv: argv, VarTarget: c.Target,
		VarAgent: c.Agent, VarKind: c.Kind, VarState: c.State,
	})
	switch {
	case err != nil && strings.Contains(err.Error(), "cost limit exceeded"):
		return false, fmt.Errorf("%w (%d): %w", ErrCost, CostLimit, err)
	case err != nil:
		return false, err
	}
	b, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("the expression gave %v, not a bool", out.Value())
	}
	return b, nil
}
