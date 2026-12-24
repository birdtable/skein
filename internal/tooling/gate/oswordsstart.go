package main

import (
	"go/ast"
	"strings"
)

// What the scan reads of how a test starts the Engine. Its socket is in the runtime folder, and a
// socket's path is short on Linux and macOS and not on Windows: a test that names a folder of its own
// is green on one and red on the others. clitest and enginetest give each case a short one.

// startedByHand adds a hit where n, in a test, gives an Engine its runtime folder, or builds skein or
// the Engine a second time and so runs it with none given.
func (r *osReader) startedByHand(n ast.Node) {
	if !r.test() {
		return
	}
	switch x := n.(type) {
	case *ast.KeyValueExpr:
		r.given(x.Key, x.Value)
	case *ast.AssignStmt:
		for i, l := range x.Lhs {
			if at, ok := l.(*ast.IndexExpr); ok && len(x.Lhs) == len(x.Rhs) {
				r.given(at.Index, x.Rhs[i])
			}
		}
	case *ast.BasicLit:
		if s, ok := r.fold(x, nil); ok {
			if name, _, set := strings.Cut(s, "="); set {
				r.byMatch("given", name, x)
			}
		}
	case *ast.CallExpr:
		r.startCall(x)
	}
}

// startCall is startedByHand for a call: one that sets a variable of the process, or builds a program.
func (r *osReader) startCall(x *ast.CallExpr) {
	if setsVariable(x) {
		r.given(x.Args[0], x.Args[1])
	}
	if r.named(x.Fun) == "github.com/birdtable/go-testkit.Build" && len(x.Args) > 0 {
		if s, ok := r.fold(x.Args[0], nil); ok {
			r.byMatch("built", strings.TrimPrefix(s, "./"), x)
		}
	}
}

// setsVariable is whether call sets a variable of the process, t.Setenv or os.Setenv.
func setsVariable(call *ast.CallExpr) bool {
	return calledName(call) == "Setenv" && len(call.Args) == 2
}

// given adds a hit where a variable is given a value, but one handed on from another environment by
// the same name: the folder enginetest gave, for a second run on the same Engine.
func (r *osReader) given(name, value ast.Expr) {
	s, ok := r.fold(name, nil)
	if !ok {
		return
	}
	if from, ok := value.(*ast.IndexExpr); ok {
		if was, ok := r.fold(from.Index, nil); ok && was == s {
			return
		}
	}
	r.byMatch("given", s, name)
}
