package repo

import (
	"go/parser"
	"go/token"
	"path"
	"strings"
	"testing"
)

// The stand-down's domain opens no file and reads no store: its request and
// the marks of its delivery are internal/facts/marks', which is their one
// reader and writer, and internal/standdown keeps only the words a close is
// refused with. A file call is an import of os, io/fs, path/filepath or
// go-files; a store is anything under internal/facts.
//
// What it costs when this fails: a second reader of the request grows
// beside facts/marks, and the day the request becomes an Engine row one of
// the two still reads the file.
func TestTheStandDownDomainOpensNoFile(t *testing.T) {
	t.Parallel()
	files := []string{"os", "io/fs", "path/filepath"}
	var bad []string
	for _, rel := range filesIn(t, goSource) {
		if path.Dir(rel) != "internal/standdown" {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), rel, repoTree(t)[rel].Data, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		for _, p := range importNames(f) {
			switch {
			case strings.HasPrefix(p, "github.com/birdtable/go-files"), strings.HasPrefix(p, "github.com/birdtable/skein/internal/facts/"):
				bad = append(bad, rel+" imports "+p)
			default:
				for _, fp := range files {
					if p == fp {
						bad = append(bad, rel+" imports "+p)
					}
				}
			}
		}
	}
	if len(bad) > 0 {
		t.Errorf("internal/standdown reads and writes its files through internal/facts/marks:\n  %s", strings.Join(bad, "\n  "))
	}
}
