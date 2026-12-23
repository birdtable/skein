//go:build cgo

package store_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// DuckDB's top-N, which a statement with both ORDER BY and LIMIT runs, leaves
// 4 semaphore handles open each run on Windows. A read of the first n rows is
// QUALIFY row_number() OVER (ORDER BY ...) <= n instead. FETCH FIRST is LIMIT
// by another name. Not seen: a statement split over two declarations, and
// SQL outside this folder.
func TestNoStatementOrdersAndLimits(t *testing.T) {
	t.Parallel()
	order, limit := regexp.MustCompile(`(?i)\bORDER\s+BY\b`), regexp.MustCompile(`(?i)\b(LIMIT|FETCH\s+FIRST)\b`)
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("the package's files: %v, %v", files, err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		// A statement is put together within one declaration, so its literals
		// are read together.
		for _, d := range f.Decls {
			var text strings.Builder
			ast.Inspect(d, func(n ast.Node) bool {
				if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
					v, err := strconv.Unquote(l.Value)
					if err != nil {
						t.Fatal(err)
					}
					text.WriteString(v)
				}
				return true
			})
			if order.MatchString(text.String()) && limit.MatchString(text.String()) {
				t.Errorf("%s: a statement with ORDER BY and LIMIT", fset.Position(d.Pos()))
			}
		}
	}
}
