package repo

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// orientation is each doc that says where the code lives, and, by the heading
// its rows are under, the folder those rows are written from.
var orientation = map[string]map[string]string{ //nolint:gochecknoglobals // the test's table, read only
	"AGENTS.md":          {"## Repo orientation": ""},
	"internal/README.md": {"# Where things live": "internal", "## kernel": "internal/kernel", "## facts": "internal/facts", "## The rest": "internal"},
	"docs/extending.md":  nil,
}

// folderRow is a row that opens with a folder, "    kernel/step/  what it is",
// and six spaces in is a folder of the row above.
var folderRow = regexp.MustCompile(`^( {4}| {6})([a-z][A-Za-z0-9_./-]*)/(?:\s|$)`)

// inCode is a path of skein's own packages in a code span, and asName what
// it names inside a package, the ".Run" of `internal/hook.Run`.
var (
	inCode = regexp.MustCompile("`(internal/[A-Za-z0-9_./-]+)")
	asName = regexp.MustCompile(`\.[A-Z][A-Za-z0-9_]*$`)
)

// A folderNamed is a folder or a file a doc names, and the line it is on.
type folderNamed struct {
	line int
	path string
}

// foldersNamed is what text names: a row's folder under a heading of bases,
// and each code span's path anywhere.
func foldersNamed(text string, bases map[string]string) []folderNamed {
	var named []folderNamed
	base, rows, parent := "", false, ""
	for i, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "#") {
			base, rows = bases[line]
		}
		if m := folderRow.FindStringSubmatch(line); m != nil && rows {
			at := path.Join(parent, m[2])
			if len(m[1]) == 4 {
				at = path.Join(base, m[2])
				parent = at
			}
			named = append(named, folderNamed{i + 1, at})
		}
		for _, m := range inCode.FindAllStringSubmatch(line, -1) {
			named = append(named, folderNamed{i + 1, path.Clean(asName.ReplaceAllString(m[1], ""))})
		}
	}
	return named
}

// Every folder the docs send a reader to is there: the rows of AGENTS.md's
// and internal/README.md's trees, and the packages they and
// docs/extending.md name in code.
//
// What it costs when this fails: an agent told where the code lives opens a
// folder that moved a release ago, and searches the tree for it.
func TestEveryFolderAgentsNamesExists(t *testing.T) {
	t.Parallel()
	for _, doc := range slices.Sorted(maps.Keys(orientation)) {
		b, err := os.ReadFile(filepath.Join(root(t), filepath.FromSlash(doc)))
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for heading := range orientation[doc] {
			if !strings.Contains(text, "\n"+heading+"\n") && !strings.HasPrefix(text, heading+"\n") {
				t.Errorf("%s has no heading %q, so its rows were not checked", doc, heading)
			}
		}
		named := foldersNamed(text, orientation[doc])
		if len(named) == 0 {
			t.Errorf("%s names no folder this test knows, so it checked nothing", doc)
		}
		for _, n := range named {
			if _, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(n.path))); err != nil {
				t.Errorf("%s:%d names %s, which is not there", doc, n.line, n.path)
			}
		}
	}
}

// A row is read under its heading alone, a deeper one from the row above, and a path in code anywhere.
func TestTheOrientationScanReadsRowsAndCode(t *testing.T) {
	t.Parallel()
	got := foldersNamed("# T\n    gone/  before\n## Tree\n    tooling/     what tests use:\n      repo/      its tests\n                 more/ of it\n    kernel/spec's Git\n## Next\n    late/  after\nsee `internal/hook.Run`, `internal/README.md` and `internal/x/<name>/`\n",
		map[string]string{"## Tree": "internal"})
	if want := []folderNamed{{4, "internal/tooling"}, {5, "internal/tooling/repo"}, {10, "internal/hook"}, {10, "internal/README.md"}, {10, "internal/x"}}; !slices.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
}
