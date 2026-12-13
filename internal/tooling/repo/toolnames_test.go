package repo

import (
	"fmt"
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// toolNames are the tools skein's code never names: the cache, install and
// store of a language's tooling are the tool's own, and skein is agnostic to
// which tools an agent runs. A name is matched whole and in any case, with
// an underscore or a dot ending it, so GOLANGCI_LINT_CACHE holds golangci.
var toolNames = []string{ //nolint:gochecknoglobals // a read-only list the rule reads
	"GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS", "GOMAXPROCS", "GOROOT", "GOPROXY",
	"node_modules", "package.json", "package-lock.json", "Makefile",
	"golangci", "gotestsum", "playwright", "npm", "npx", "pnpm", "yarn", "cargo", "pip", "pytest", "webpack",
}

var toolName = regexp.MustCompile(`(?i)(^|[^a-z0-9])(` + strings.Join(escaped(toolNames), "|") + `)([^a-z0-9]|$)`)

func escaped(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = regexp.QuoteMeta(n)
	}
	return out
}

// toolNameExceptions are the files outside the adapters that may name a
// tool, each with why. Only a file that reads a tool's name as data, never
// one that manages the tool's folders or flags, belongs here.
var toolNameExceptions = map[string]string{ //nolint:gochecknoglobals // a read-only table of named files
	"internal/view/read/agent.go":          "the agent view labels a process by the program it runs",
	"internal/domain/redact/rules_more.go": "a registry token's shape is a secret to redact, not a tool skein runs",
}

// toolNameSource is whether rel is code the rule holds: non-test Go under
// cmd and internal, outside the adapters (which are where a program is run,
// R8) and the tooling that only tests use.
func toolNameSource(rel string) bool {
	return goSource(rel) &&
		!strings.HasPrefix(rel, "internal/adapters/") &&
		!strings.HasPrefix(rel, "internal/tooling/")
}

// toolNameHits are the places src, a Go file, names a tool in a string, as "line: name". Comments are left out: a comment may say what a
// line is not.
func toolNameHits(src []byte) []string {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0) // comments are skipped
	var hits []string
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return hits
		}
		if tok != token.STRING { // a local named gopath is a name, a string is what reaches a tool
			continue
		}
		if m := toolName.FindStringSubmatch(lit); m != nil {
			if h := fmt.Sprintf("%d: %s", fset.Position(pos).Line, strings.ToLower(m[2])); !slices.Contains(hits, h) {
				hits = append(hits, h)
			}
		}
	}
}

// skein manages no tool's cache, install or store, and is agnostic to the
// tools its agents use: it gives them safe, observable, configurable places.
// So code outside the adapters, the tests and the example configuration never
// names GOCACHE, node_modules, npm, a Makefile and the like, except in the
// named files above.
//
// What it costs when this fails: skein starts to know one language's tooling,
// and the next tool an agent uses is one more thing it has to be taught.
func TestNoCodeOutsideTheAdaptersNamesATool(t *testing.T) {
	t.Parallel()
	files := filesIn(t, toolNameSource)
	if len(files) < 100 {
		t.Fatalf("read %d files: the guard looked at almost nothing", len(files))
	}
	tree := repoTree(t)
	used := map[string]bool{}
	for _, rel := range files {
		hits := toolNameHits(tree[rel].Data)
		if _, ok := toolNameExceptions[rel]; ok {
			used[rel] = len(hits) > 0
			continue
		}
		for _, h := range hits {
			t.Errorf("%s:%s names a tool: skein manages none, so this belongs in an adapter, a test or an example config, or the file is a named exception in toolnames_test.go with its reason", rel, h)
		}
	}
	for rel := range toolNameExceptions {
		if !slices.Contains(files, rel) || !used[rel] {
			t.Errorf("%s is a named exception that names no tool or is no file: delete its row", rel)
		}
	}
}

// The rule tells a name in code from one in a comment, a planted GOCACHE in
// internal/app from none, and a word that only holds a tool's letters.
//
// What it costs when this fails: the guard above passes on code that names a
// tool, or fails on words that do not.
func TestTheToolNameRuleSeesWhatItShould(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src  string
		want int
	}{
		{"package app\n\nvar cache = \"GOCACHE\"\n", 1},
		{"package app\n\nfunc f() { _ = os.Getenv(\"GOMAXPROCS\") }\n", 1},
		{"package app\n\nvar gopath = 1\n", 0},
		{"package app\n\nvar x = \"GOLANGCI_LINT_CACHE\"\n", 1},
		{"package app\n\nvar x = \"look in node_modules/.bin\"\n", 1},
		{"package app\n\n// GOCACHE is not read here\nvar x = 1\n", 0},
		{"package app\n\nvar pipeline, mpm = 1, \"npmish\"\n", 0},
		{"package app\n\nvar x = \"a pipe\"\n", 0},
	} {
		if got := len(toolNameHits([]byte(c.src))); got != c.want {
			t.Errorf("%q: %d hits, want %d", c.src, got, c.want)
		}
	}
	if toolNameSource("internal/app/x.go") != true || toolNameSource("internal/adapters/git/x.go") || toolNameSource("internal/app/x_test.go") || toolNameSource("internal/tooling/gate/x.go") {
		t.Error("the rule holds the wrong files: internal/app yes; adapters, tooling and tests no")
	}
}
