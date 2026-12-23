package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// onCallName is on-call as a name spells it: OnCall, onCall, oncall, ONCALL,
// on_call or on-call, a word of its own, so sessionCalls is none.
var onCallName = regexp.MustCompile(`(^|[^A-Za-z])([oO]n[-_]?[cC]all|ON[-_]?CALL)|[a-z0-9]On[-_]?[cC]all`)

// A fleet has one kind of worker: no flag, type, function, field or
// variable of skein's is named on-call. A flag is a string literal that is
// a name and nothing else, so the words of a sentence are not read. The list
// of retired words holds the word, and is not read.
//
// What it costs when this fails: a second kind of worker is back, and with
// it the hand-over of a fleet between the two, which nine drains of race
// fixes did not settle.
func TestNothingIsNamedOnCall(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"OnCall": true, "onCall": true, "EngineOnCall": true, "OnCallQueue": true, "on-call": true, "--on-call": true, "acme@on-call": true, "oncall": true,
		"sessionCalls": false, "actionCalled": false, "Conceal": false, "reasonCall": false,
	} {
		if got := onCallName.MatchString(name); got != want {
			t.Errorf("%s read as on-call: %v, want %v", name, got, want)
		}
	}
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	for path, f := range tree {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "/repo/oneworker_test.go") || path == wordsFile {
			continue
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, f.Data, parser.SkipObjectResolution)
		if err != nil {
			continue // a fixture that is not Go: the build holds the rest
		}
		if onCallName.MatchString(path) {
			t.Errorf("%s: a file named on-call", path)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			name := ""
			switch n := n.(type) {
			case *ast.Ident:
				name = n.Name
			case *ast.BasicLit:
				if s, err := strconv.Unquote(n.Value); err == nil && !strings.ContainsAny(s, " \n") {
					name = s
				}
			}
			if name != "" && onCallName.MatchString(name) {
				t.Errorf("%s: %q is named on-call: a fleet has one kind of worker", set.Position(n.Pos()), name)
			}
			return true
		})
	}
}
