package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// serviceToolAt is the one package whose strings may name the system's
// service tool: the adapter go-proc/service runs it through.
const serviceToolAt = "internal/adapters/service/"

// serviceToolWord is a string that names the service tool, or sudo.
var serviceToolWord = regexp.MustCompile(`\b(launchctl|systemctl|sudo)\b`)

// serviceToolKept is the files outside the adapter whose strings name one,
// each with why: none of them runs it.
func serviceToolKept() map[string]string {
	return map[string]string{
		"internal/surfaces/cli/ui/ui.go": "Rook, the house's, copied as it is: its next step for Docker names sudo and systemctl for a person to type",
		"internal/cli/cmd/root.go":       "the refusal of a run as root tells the person to run skein without sudo (R6)",
	}
}

// Skein reaches the system's service tool only through the adapter,
// and never asks for root. A string anywhere else that names launchctl,
// systemctl or sudo is a call, or a step for a person, that has gone round
// it; the files kept say why theirs is neither.
//
// What it costs when this fails: a command builds its own launchctl or
// systemctl line, which a fake behind go-proc/service never sees, or tells
// a person to run skein as root.
func TestOnlyTheServiceAdapterNamesTheServiceTool(t *testing.T) {
	t.Parallel()
	var found []string
	seen := map[string]bool{}
	shipped(t, []int{kernel, adapters, facts, domain, app, surfaces, binary}, func(path string, src []byte) {
		f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !serviceToolWord.MatchString(s) {
				return true
			}
			switch _, kept := serviceToolKept()[path]; {
			case strings.HasPrefix(path, serviceToolAt):
				seen[serviceToolAt] = true
			case kept:
				seen[path] = true
			default:
				found = append(found, path+": "+s)
			}
			return true
		})
	})
	if !seen[serviceToolAt] {
		t.Fatalf("%s names no service tool, so this test does not read strings as it thinks", serviceToolAt)
	}
	for path := range serviceToolKept() {
		if !seen[path] {
			t.Errorf("%s no longer names the service tool or sudo: take it out of serviceToolKept", path)
		}
	}
	slices.Sort(found)
	for _, f := range found {
		t.Errorf("%s: only %s names the service tool, and skein never asks for root (#3452)", f, serviceToolAt)
	}
}
