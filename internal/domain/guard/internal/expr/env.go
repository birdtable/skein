// Package expr is a rule's when: a typed expression over the call a rule
// is asked about, compiled and type-checked by cel-go when check reads the
// roster, so a mistake is told at its line before any call reaches it, and
// evaluated under a cost limit, so a rule can't loop.
package expr

import (
	"fmt"
	"strings"

	"cel.dev/cel-go/cel"
)

// The names an expression reads, each typed.
const (
	VarTool   = "tool"   // the tool called, such as Bash
	VarArgv   = "argv"   // its command line, one word each
	VarTarget = "target" // the path or the ref the call is about
	VarAgent  = "agent"  // the agent making the call
	VarKind   = "kind"   // the agent's kind
	VarState  = "state"  // the agent's state, as skein reads it
)

// env is the one environment every expression is compiled in.
func env() (*cel.Env, error) {
	return cel.NewEnv(
		cel.Variable(VarTool, cel.StringType),
		cel.Variable(VarArgv, cel.ListType(cel.StringType)),
		cel.Variable(VarTarget, cel.StringType),
		cel.Variable(VarAgent, cel.StringType),
		cel.Variable(VarKind, cel.StringType),
		cel.Variable(VarState, cel.StringType),
	)
}

// A Program is an expression that compiled to a yes or no.
type Program struct {
	prg cel.Program
}

// Compile is src, written at at (file:line of its key in the roster),
// parsed and type-checked. It must give a bool. An error says where, at the
// roster's line, the column in the expression, and what is wrong.
func Compile(src, at string) (*Program, error) {
	e, err := env()
	if err != nil {
		return nil, err
	}
	ast, iss := e.Compile(src)
	if iss.Err() != nil {
		errs := iss.Errors()
		lines := make([]string, 0, len(errs))
		for _, x := range errs {
			lines = append(lines, fmt.Sprintf("%s, column %d: %s", where(at, x.Location.Line()), x.Location.Column()+1, x.Message))
		}
		return nil, fmt.Errorf("%s", strings.Join(lines, "\n"))
	}
	if !ast.OutputType().IsExactType(cel.BoolType) {
		return nil, fmt.Errorf("%s: the expression gives %s, and a rule's when gives a bool", at, ast.OutputType())
	}
	prg, err := e.Program(ast, cel.CostLimit(CostLimit))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	return &Program{prg: prg}, nil
}

// where is at, a file:line, moved down to the expression's line n, for an
// expression written over more than one line.
func where(at string, n int) string {
	file, line, ok := strings.Cut(at, ":")
	var l int
	if _, err := fmt.Sscan(line, &l); !ok || err != nil || n <= 1 {
		return at
	}
	return fmt.Sprintf("%s:%d", file, l+n-1)
}
