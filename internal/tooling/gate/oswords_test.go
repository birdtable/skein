package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// osTree is the clone's root from this package.
func osTree() string { return filepath.Join("..", "..", "..") }

// osRealTable is gate/os-words.txt as it stands.
func osRealTable(t *testing.T) []osWord {
	t.Helper()
	g, has, err := osGateAt(osTree(), false)
	if err != nil || !has {
		t.Fatalf("the table is not read: %v %v", has, err)
	}
	return g.table
}

// osIDs is the ids of the hits in each of files, sorted, each as often as it was hit.
func osIDs(t *testing.T, table []osWord, files map[string]string) map[string][]string {
	t.Helper()
	found, err := osScan(table, slices.Sorted(maps.Keys(files)), func(p string) ([]byte, error) { return []byte(files[p]), nil })
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for f, hits := range found {
		for _, h := range hits {
			out[f] = append(out[f], h.id)
		}
		slices.Sort(out[f])
	}
	return out
}

// An osPlant is a Go file under testdata/oswords, where the scan does not look: its path, the ids it
// is red for ("-" for none), and what it shows.
type osPlant struct{ rel, want, name, src string }

// osPlants reads a file of them: "-- <path> | <ids> | <name>", then the source.
func osPlants(t *testing.T, file string) []osPlant {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "oswords", file))
	if err != nil {
		t.Fatal(err)
	}
	var out []osPlant
	for _, part := range strings.Split("\n"+string(b), "\n-- ")[1:] {
		head, src, _ := strings.Cut(part, "\n")
		f := strings.Split(head, " | ")
		if len(f) != 3 {
			t.Fatalf("%s: %q is no plant's head", file, head)
		}
		out = append(out, osPlant{f[0], strings.TrimPrefix(f[1], "-"), f[2], src})
	}
	return out
}

// Each plant is red by its own ids and no other: a word of each kind, matched each way, with the near
// miss beside it (words.txt); a path separator, a hit where it is compared with a fixed one, one step
// into a function it is given to included, and none where it splits, joins or trims (separators.txt,
// as the rule's owner has it); a test that sets a folder's variable without its twin, reads a file's
// mode, or compares a path with one written with / (tests.txt); a program a Taskfile or a script
// builds with no .exe (recipes.txt); a value that stands for a system, compared, and each reading of the
// name that holds the answer (values.txt).
//
// What it costs when this fails: a system's folder, program or name goes into skein with no row, or
// a file that knows no system is refused.
func TestEachOSPlantIsRedByItsOwnID(t *testing.T) {
	t.Parallel()
	table := osRealTable(t)
	for _, file := range osPlantFiles() {
		for _, p := range osPlants(t, file) {
			if got := strings.Join(osIDs(t, table, map[string]string{p.rel: p.src})[p.rel], " "); got != p.want {
				t.Errorf("%s, %s: the scan reads %q, want %q in\n%s", file, p.name, got, p.want, p.src)
			}
		}
	}
}

// osPlantFiles are the files of plants, each red by its own ids.
func osPlantFiles() []string {
	return []string{"words.txt", "separators.txt", "tests.txt", "recipes.txt", "values.txt"}
}

// osMadePlant is a file that names w, made from its own word, and false where the word is a pattern, or
// is looked for in more than a name: such a row has a plant by hand.
func osMadePlant(w osWord) (string, bool) {
	text := func(s string) string { return "package p\n\nvar v = " + strconv.Quote(s) + "\n" }
	switch w.match {
	case "rooted":
		return text(w.word + "/x"), true
	case "first", "first-any", "env", "env-any":
		return text(w.word), true
	case "envs":
		return text(w.word + "X"), true
	case "suffix":
		return text("x" + w.word), true
	case "name":
		return "package p\n\nvar v = spec." + w.word + "\n", true
	case "import":
		return "package p\n\nimport _ " + strconv.Quote(w.word) + "\n", true
	case "selector":
		dot := strings.LastIndex(w.word, ".")
		return "package p\n\nimport x " + strconv.Quote(w.word[:dot]) + "\n\nvar v = x" + w.word[dot:] + "\n", true
	}
	return "", false
}

// Every row of the table has a plant that is red for it, and not every kind alone: one made from the
// row's own word, or one by hand. A row that waits hits nothing (TestTheOSListsAreExactAndOnlyFall).
//
// What it costs when this fails: a row whose word is written wrong finds nothing, and the check is
// green over what it was put there to refuse.
func TestEveryOSRowHasARedPlant(t *testing.T) {
	t.Parallel()
	red := map[string]bool{}
	for _, file := range osPlantFiles() {
		for _, p := range osPlants(t, file) {
			for id := range strings.FieldsSeq(p.want) {
				red[id] = true
			}
		}
	}
	table := osRealTable(t)
	for _, w := range table {
		src, made := osMadePlant(w)
		switch {
		case w.match == "id":
		case made:
			if got := osIDs(t, table, map[string]string{"p/a.go": src})["p/a.go"]; !slices.Contains(got, w.id) {
				t.Errorf("%s is not red for its own word: the scan reads %q in\n%s", w.id, got, src)
			}
		case !red[w.id]:
			t.Errorf("no plant is red for %s, %s %s: add one to testdata/oswords", w.id, w.match, w.word)
		}
	}
}

// A word split over a + is seen, through the constants of the file and of its package's other files,
// once, where the join is.
//
// What it costs when this fails: a program's name in two halves is no program to the check.
func TestAJoinedConstantIsReadWhole(t *testing.T) {
	t.Parallel()
	files, plants := map[string]string{}, osPlants(t, "joined.txt")
	for _, p := range plants {
		files[p.rel] = p.src
	}
	got := osIDs(t, osRealTable(t), files)
	for _, p := range plants {
		if ids := strings.Join(got[p.rel], " "); ids != p.want {
			t.Errorf("%s: the scan reads %q, want %q", p.name, ids, p.want)
		}
	}
}

// The scan refuses what it cannot read: a table's row that is not whole, an id twice, a match it does
// not know, a Go file that does not parse. None is a pass.
func TestTheOSScanRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"a | path | /zz | rooted | - | why":                                       "line 1 is not",
		"a | path | /zz | sideways | - | why | use":                               "sideways is no way to match",
		"a | path | /zz | rooted | - | w | u\na | path | /x | rooted | - | w | u": "line 2: the id a is given twice",
		"a | code | ( | text | - | why | use":                                     "no way to match",
	} {
		if _, err := osTable([]byte(text), false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the table %q: %v, want %q", text, err, want)
		}
	}
	if old, err := osTable([]byte("a | path | /zz | sideways | - | why | use"), true); err != nil || len(old) != 0 {
		t.Errorf("a match this gate no longer knows, in the merge base's table: %v, %v, want it passed over", old, err)
	}
	for _, src := range []string{"package", "//go:build linux &&\n\npackage p\n"} {
		if _, err := osScan(nil, []string{"p/a.go"}, func(string) ([]byte, error) { return []byte(src), nil }); err == nil {
			t.Errorf("%q reads as a pass", src)
		}
	}
	if _, err := osRows([]byte("p/a.go path-etc 1 -\n")); err == nil {
		t.Error("a row with no words for what removes it is taken")
	}
	if _, err := osCounts([]byte("0 p/a_test.go why\n"), false); err == nil {
		t.Error("a test file's row of 0 is taken")
	}
	for _, row := range []string{"1 p/a_test.go\n", "1 p/a_test.go -\n"} {
		if _, err := osCounts([]byte(row), false); err == nil || !strings.Contains(err.Error(), "line 1 gives no reason") {
			t.Errorf("a test file's row with no reason, %q: %v, want it refused", row, err)
		}
	}
}

// osRun is what gate oswords says of a tree of files under lists, held to base, a tree's lists and
// what git says changed since, or nil for a base that has none.
func osRun(t *testing.T, files, lists, base map[string]string) (int, string) {
	t.Helper()
	root, was := isolate.TempDir(t), isolate.TempDir(t)
	put := func(dir string, files map[string]string) {
		for p, text := range files {
			at := filepath.Join(dir, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(root, files)
	put(root, lists)
	for p, text := range base {
		put(was, map[string]string{filepath.Base(osBase("", p)): text})
	}
	var out bytes.Buffer
	code := oswords(root, was, "", strings.NewReader(strings.Join(slices.Sorted(maps.Keys(files)), "\n")), &lines{w: &out}, &lines{w: &out})
	return code, out.String()
}

// The lists are exact and only fall: each way a list and the tree, or a list and the merge base's,
// can differ is red with its reason, and what may change is green.
//
// What it costs when this fails: a file gains a system's word under an old row, a dead row hides the
// next one, or a branch adds a row for itself.
func TestTheOSListsAreExactAndOnlyFall(t *testing.T) {
	t.Parallel()
	const etc = "path-etc | path | /zz | rooted | - | Unix's settings | appdirs.System\n"
	const linux = "name-linux | system | yy | first-any | - | a system's name | the capability\n"
	const wait = "new-test | waits | name-linux | id | - | why | until\n"
	other := "package p\n\nvar a = \"yy\"\n"
	one, two := "package p\n\nvar a = \"/zz/x\"\n", "package p\n\nvar a, b = \"/zz/x\", \"/zz/y\"\n"
	lists := func(table, rows, tests string) map[string]string {
		return map[string]string{osTableFile: table, osListFile: rows, osTestsFile: tests}
	}
	row := func(p, n string) string { return p + " path-etc " + n + " - the move\n" }
	// a tree of one file with a system's code, whose rows in the exemptions are of paths
	code := func(file string, paths ...string) map[string]string {
		l := lists("import-syscall | code | syscall | import | - | why | use\n", file+" import-syscall 1 - x\n", "")
		for _, p := range paths {
			l[osExemptFile] += "    path: " + p + "\n"
		}
		return l
	}
	calls := "package p\n\nimport \"syscall\"\n"
	const start = "test-run-folder | code | XX | given | - | why | use\n"
	for _, c := range []struct {
		name             string
		files, now, base map[string]string
		want             string // "" is green
		git              string // what git says was added or moved since the base
	}{
		{"exact", map[string]string{"p/a.go": one, "p/a_test.go": two}, lists(etc, row("p/a.go", "1"), "2 p/a_test.go why\n"), nil, "", ""},
		{"no row", map[string]string{"p/a.go": one}, lists(etc, "", ""), nil, `its row allows 0:` + "\n" + `    line 3, path-etc "/zz/x": Unix's settings. Use appdirs.System`, ""},
		{"above its row", map[string]string{"p/a.go": two}, lists(etc, row("p/a.go", "1"), ""), nil, "2 times, and its row allows 1", ""},
		{"below its row", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "2"), ""), nil, "now holds 1: lower the row", ""},
		{"a dead row", map[string]string{"p/a.go": "package p\n"}, lists(etc, row("p/a.go", "1"), ""), nil, "take the row off", ""},
		{"a file that is gone", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "1")+row("p/b.go", "1"), ""), nil, "p/b.go path-etc has a row and nothing", ""},
		{"two rows", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "1")+row("p/a.go", "1"), ""), nil, "has two rows", ""},
		{"a test file with no row", map[string]string{"p/a_test.go": one}, lists(etc, "", ""), nil, "in a test: clitest's environment for a run of skein, enginetest", ""},
		{"places the check can't see", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "0")+row("p/a.go", "1")+row("p/a.go", "0"), ""), lists(etc, row("p/a.go", "1"), ""), "", ""},
		{"a row of 0 allows nothing", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "0"), ""), nil, "its row allows 0", ""},
		{"a row of 0 for a file that is gone", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "1")+row("p/b.go", "0"), ""), nil, "p/b.go path-etc has a row of 0 and the file is gone", ""},
		{"as the base has it", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "1"), ""), lists(etc, row("p/a.go", "1"), ""), "", ""},
		{"fallen", map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "1"), ""), lists(etc, row("p/a.go", "2")+row("p/b.go", "1"), ""), "", ""},
		{"a count that rose", map[string]string{"p/a.go": two}, lists(etc, row("p/a.go", "2"), ""), lists(etc, row("p/a.go", "1"), ""), "p/a.go path-etc: 1 more than the list at the merge base allows", ""},
		{"a row the base lacks", map[string]string{"p/a.go": one, "p/b.go": one}, lists(etc, row("p/a.go", "1")+row("p/b.go", "1"), ""), lists(etc, row("p/a.go", "1"), ""), "p/b.go path-etc: 1 more than", "A\tp/b.go\n"},
		{"a test's count that rose", map[string]string{"p/a_test.go": two}, lists(etc, "", "2 p/a_test.go why\n"), lists(etc, "", "1 p/a_test.go why\n"), "p/a_test.go: 1 more than", ""},
		{"a test's row the base gave no reason", map[string]string{"p/a_test.go": one}, lists(etc, "", "1 p/a_test.go why\n"), lists(etc, "", "2 p/a_test.go\n"), "", ""},
		{"a test's count that rose over a row with no reason", map[string]string{"p/a_test.go": two}, lists(etc, "", "2 p/a_test.go why\n"), lists(etc, "", "1 p/a_test.go\n"), "p/a_test.go: 1 more than", ""},
		{"a swap in one file", map[string]string{"p/a.go": other}, lists(etc+linux, "p/a.go name-linux 1 - x\n", ""), lists(etc+linux, row("p/a.go", "1"), ""), "p/a.go name-linux: 1 more than", ""},
		{"a file that moved", map[string]string{"q/a.go": one}, lists(etc, row("q/a.go", "1"), ""), lists(etc, row("p/a.go", "1"), ""), "", "R090\tp/a.go\tq/a.go\n"},
		{"a file that moved and grew", map[string]string{"q/a.go": two}, lists(etc, row("q/a.go", "2"), ""), lists(etc, row("p/a.go", "1"), ""), "q/a.go path-etc: 1 more than", "R090\tp/a.go\tq/a.go\n"},
		{"a file that was copied", map[string]string{"p/a.go": one, "q/a.go": one}, lists(etc, row("p/a.go", "1")+row("q/a.go", "1"), ""), lists(etc, row("p/a.go", "1"), ""), "q/a.go path-etc: 1 more than", "A\tq/a.go\n"},
		{"a move onto a file that had a row", map[string]string{"q/a.go": two}, lists(etc, row("q/a.go", "2"), ""), lists(etc, row("p/a.go", "1")+row("q/a.go", "1"), ""), "q/a.go path-etc: 1 more than", ""},
		{"a system's code with its row", map[string]string{"p/a.go": calls}, code("p/a.go", "p/a.go"), code("p/a.go", "p/a.go"), "", ""},
		{"a system's code with no row", map[string]string{"p/a.go": calls}, code("p/a.go"), nil, "p/a.go carries a system's own code with no row in gate/exemptions.yaml", ""},
		{"a row for a file with none", map[string]string{"p/a.go": calls, "p/b.go": "package p\n"}, code("p/a.go", "p/a.go", "p/b.go"), nil, "p/b.go has a row in gate/exemptions.yaml and carries no system's code now", ""},
		{"a row the base's exemptions lack", map[string]string{"p/a.go": calls}, code("p/a.go", "p/a.go"), code("p/a.go"), "gate/exemptions.yaml adds p/a.go", ""},
		{"a system's code that moved", map[string]string{"q/a.go": calls}, code("q/a.go", "q/a.go"), code("p/a.go", "p/a.go"), "", "R090\tp/a.go\tq/a.go\n"},
		{"a file that was split", map[string]string{"p/a.go": one, "p/b.go": one}, lists(etc, row("p/a.go", "1")+row("p/b.go", "1"), ""), lists(etc, row("p/a.go", "2"), ""), "", "A\tp/b.go\n"},
		{"a split that grew", map[string]string{"p/a.go": one, "p/b.go": two}, lists(etc, row("p/a.go", "1")+row("p/b.go", "2"), ""), lists(etc, row("p/a.go", "2"), ""), "p/b.go path-etc: 2 more than", "A\tp/b.go\n"},
		{"a new test file whose word waits", map[string]string{"p/a_test.go": other}, lists(linux+wait, "", "1 p/a_test.go why\n"), lists(linux+wait, "", ""), "", "A\tp/a_test.go\n"},
		{"a new test file with another word too", map[string]string{"p/a_test.go": other + "\nvar b = \"/zz\"\n"}, lists(etc+linux+wait, "", "2 p/a_test.go why\n"), lists(etc+linux+wait, "", ""), "p/a_test.go: 2 more than", "A\tp/a_test.go\n"},
		{"an old test file whose word waits", map[string]string{"p/a_test.go": other + "\nvar b = \"yy\"\n"}, lists(linux+wait, "", "2 p/a_test.go why\n"), lists(linux+wait, "", "1 p/a_test.go why\n"), "p/a_test.go: 1 more than", ""},
		{"a new test file that sets a word that waits for itself", map[string]string{"p/a_test.go": "package p\n\nfunc TestA(t *testing.T) { t.Setenv(\"yy\", \"\") }\n"}, lists(linux+wait+"test-yy | code | yy zz | home | - | why | use\n", "", "2 p/a_test.go why\n"), lists(linux+wait+"test-yy | code | yy zz | home | - | why | use\n", "", ""), "p/a_test.go: 2 more than", "A\tp/a_test.go\n"},
		{"a new test file that asks a mode", map[string]string{"p/a_test.go": "package p\n\nvar m = fi.Mode()\n\nvar b = m.Perm()\n"}, lists("code-mode | code | Mode | mode | - | why | use\n", "", "1 p/a_test.go why\n"), lists("code-mode | code | Mode | mode | - | why | use\n", "", ""), "p/a_test.go: 1 more than", "A\tp/a_test.go\n"},
		{"a new test file that starts an Engine by hand", map[string]string{"p/a_test.go": "package p\n\nvar env = map[string]string{\"XX\": dir}\n"}, lists("env-x | environment | XX | env | - | why | use\nnew-test | waits | env-x | id | - | why | until\n"+start, "", "2 p/a_test.go why\n"), lists("env-x | environment | XX | env | - | why | use\nnew-test | waits | env-x | id | - | why | until\n"+start, "", ""), "p/a_test.go: 2 more than", "A\tp/a_test.go\n"},
		{"a Taskfile's program with no row", map[string]string{"Taskfile.yml": "tasks:\n  a:\n    cmds: [go build -o x ./x]\n"}, lists("build-exe | program | go build -o | output | - | why | {{exeExt}}\n", "", ""), nil, `line 3, build-exe "x": why. Use {{exeExt}}`, ""},
		{"a word new to the table", map[string]string{"p/a.go": other}, lists(etc+linux, "p/a.go name-linux 1 - x\n", ""), lists(etc, "", ""), "", ""},
		{"a word new to the table, in a test", map[string]string{"p/a_test.go": other}, lists(etc+linux, "", "1 p/a_test.go why\n"), lists(etc, "", ""), "", ""},
		{"a word new to the table, in a new test", map[string]string{"p/a_test.go": other}, lists(etc+linux, "", "1 p/a_test.go why\n"), lists(etc, "", ""), "p/a_test.go: 1 more than", "A\tp/a_test.go\n"},
		{"a word new to the table frees no test's count", map[string]string{"p/a_test.go": two}, lists(etc+linux, "", "2 p/a_test.go why\n"), lists(etc, "", "1 p/a_test.go why\n"), "p/a_test.go: 1 more than", ""},
		{"a word new to the table frees no new test", map[string]string{"p/a_test.go": one}, lists(etc+linux, "", "1 p/a_test.go why\n"), lists(etc, "", ""), "p/a_test.go: 1 more than", "A\tp/a_test.go\n"},
		{"a word that changed frees no other's count", map[string]string{"p/a.go": two}, lists(etc+linux, row("p/a.go", "2"), ""), lists(etc+strings.Replace(linux, "yy", "xx", 1), row("p/a.go", "1"), ""), "p/a.go path-etc: 1 more than", ""},
		{"a test that went gives a new one nothing", map[string]string{"p/b_test.go": other}, lists(etc+linux, "", "1 p/b_test.go why\n"), lists(etc+linux, "", "2 p/a_test.go why\n"), "p/b_test.go: 1 more than", "A\tp/b_test.go\n"},
		{"a test that fell gives a new one nothing", map[string]string{"p/a_test.go": one, "p/b_test.go": one}, lists(etc, "", "1 p/a_test.go why\n1 p/b_test.go why\n"), lists(etc, "", "2 p/a_test.go why\n"), "p/b_test.go: 1 more than", "A\tp/b_test.go\n"},
		{"a test that moved", map[string]string{"q/a_test.go": two}, lists(etc, "", "2 q/a_test.go why\n"), lists(etc, "", "2 p/a_test.go why\n"), "", "R090\tp/a_test.go\tq/a_test.go\n"},
		{"a file that went gives another nothing", map[string]string{"q/b.go": one}, lists(etc, row("q/b.go", "1"), ""), lists(etc, row("p/a.go", "1"), ""), "q/b.go path-etc: 1 more than", "A\tq/b.go\n"},
		{"a split into the folder below", map[string]string{"p/a.go": one, "p/q/b.go": one}, lists(etc, row("p/a.go", "1")+row("p/q/b.go", "1"), ""), lists(etc, row("p/a.go", "2"), ""), "", "A\tp/q/b.go\n"},
		{"a split into another folder", map[string]string{"p/a.go": one, "q/b.go": one}, lists(etc, row("p/a.go", "1")+row("q/b.go", "1"), ""), lists(etc, row("p/a.go", "2"), ""), "q/b.go path-etc: 1 more than", "A\tq/b.go\n"},
		{"a split of two files", map[string]string{"p/a.go": one, "p/b.go": one, "p/c.go": two}, lists(etc, row("p/a.go", "1")+row("p/b.go", "1")+row("p/c.go", "2"), ""), lists(etc, row("p/a.go", "2")+row("p/b.go", "2"), ""), "p/c.go path-etc: 2 more than", "A\tp/c.go\n"},
	} {
		if c.base != nil {
			c.base[osChangesFile] = c.git
		}
		code, out := osRun(t, c.files, c.now, c.base)
		if (code == 0) != (c.want == "") || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, want %q in\n%s", c.name, code, c.want, out)
		}
	}
	if code, out := osRun(t, map[string]string{"p/a.go": one}, lists(etc, row("p/a.go", "1"), ""), lists(etc, row("p/a.go", "1"), "")); code != 1 || !strings.Contains(out, "base-os-changes.txt") {
		t.Errorf("a base with lists and nothing of git's reads as a pass: %d %s", code, out)
	}
	if code, out := osRun(t, nil, lists(etc, "", ""), nil); code != 1 || !strings.Contains(out, "no file was handed in") {
		t.Errorf("a run handed no file reads as a pass: %d %s", code, out)
	}
}

// The tree is within its lists, tests and all. The member reads it on a branch's push; here it is
// read by the drain's go test too, where two branches' counts meet.
func TestTheTreeIsWithinItsOSLists(t *testing.T) {
	t.Parallel()
	files, code := isolate.Exec(t, osTree(), testkit.Clean(os.Environ()), "", "git", "ls-files")
	if code != 0 {
		t.Fatalf("git ls-files: %s", files)
	}
	var out bytes.Buffer
	if code := oswords(osTree(), isolate.TempDir(t), "", strings.NewReader(files), &lines{w: &out}, &lines{w: &out}); code != 0 {
		t.Errorf("%s\nafter a merge: git ls-files | go run ./internal/tooling/gate oswords -write", out.String())
	}
}

// Each id a row of gate/exemptions.yaml is owed for is a word of the table, and a file its plant puts
// in the tree with no row is named, by the check a branch push runs.
//
// What it costs when this fails: the scan sees a system's code and never asks for its row, so gragas
// and the linter's exclusion hold a list that is not the tree's.
func TestEachKindOfSystemCodeWantsItsRow(t *testing.T) {
	t.Parallel()
	table, plants := osRealTable(t), osPlants(t, "words.txt")
	for _, id := range osCode() {
		i := slices.IndexFunc(plants, func(p osPlant) bool { return p.want == id })
		if i < 0 {
			t.Errorf("no plant is red for %s alone", id)
			continue
		}
		p := plants[i]
		hits, err := osScan(table, []string{p.rel}, func(string) ([]byte, error) { return []byte(p.src), nil })
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(exemptProblems(hits, nil), "\n"); !strings.Contains(got, p.rel+" carries a system's own code") || !strings.Contains(got, id) {
			t.Errorf("%s: a file with no row is not named: %q", id, got)
		}
		if got := exemptProblems(hits, []string{p.rel}); len(got) > 0 {
			t.Errorf("%s: a file with its row is refused: %q", id, got)
		}
	}
	hits := map[string][]osHit{"p/a.go": {{id: "path-etc", text: "/zz", line: 1}}}
	if got := exemptProblems(hits, nil); len(got) > 0 {
		t.Errorf("a system's word that is no code of its is asked for a row: %q", got)
	}
}

// A drain's own push runs no os-words, and a builder's machine may have pushed nothing, so the drain's
// hosted run holds the three files to main's, and the member hands the check each of them.
//
// What it costs when this fails: a row added on a branch nobody pushed lands with the drain.
func TestTheHostedRunHoldsTheOSLists(t *testing.T) {
	t.Parallel()
	taskfile := read(t, "Taskfile.yml")
	hosted := taskBlock(taskfile, "ci-os-files")
	for _, want := range []string{"os-files os-words {{.PASS}} BASE={{shellQuote .CI_BASE}}", "judge os-files os-words"} {
		if !strings.Contains(hosted, want) {
			t.Errorf("task ci-os-files has no %q:\n%s", want, hosted)
		}
	}
	member := taskBlock(taskfile, "os-words")
	for _, f := range []string{osTableFile, osListFile, osTestsFile, osExemptFile} {
		if !strings.Contains(member, filepath.Base(filepath.FromSlash(f))) {
			t.Errorf("task os-words does not write the merge base's %s", f)
		}
	}
}

// oswords -write keeps the rows of 0, which no hit of the scan's would bring back, each once and in
// its place, and a test file's reason beside its new count. A test file with no row gets one that
// asks for its reason.
func TestTheOSListIsWrittenWithThePlacesItCannotSee(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	rows := "# head\np/a.go path-etc 0 - one\np/a.go path-etc 0 - two\np/a.go path-etc 5 - why\np/b.go path-etc 0 - three\n"
	for p, text := range map[string]string{
		"p/a.go": "package p\n\nvar a = \"/zz/x\"\n", "p/b.go": "package p\n", osListFile: rows, osTestsFile: "# tests\n2 p/a_test.go the subject\n",
		"p/a_test.go": "package p\n\nvar a = \"/zz/x\"\n", "p/b_test.go": "package p\n\nvar b = \"/zz/x\"\n",
		osTableFile: "path-etc | path | /zz | rooted | - | why | use\n",
	} {
		write(t, root, p, text)
	}
	var out bytes.Buffer
	if code := oswords(root, "", "-write", strings.NewReader("p/a.go\np/a_test.go\np/b.go\np/b_test.go\n"), &lines{w: &out}, &lines{w: &out}); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if got, want := textOf(t, filepath.Join(root, filepath.FromSlash(osListFile))), strings.Replace(rows, " 5 ", " 1 ", 1); got != want {
		t.Errorf("the list is written as\n%s\nwant\n%s", got, want)
	}
	if got, want := textOf(t, filepath.Join(root, filepath.FromSlash(osTestsFile))), "# tests\n1 p/a_test.go the subject\n1 p/b_test.go -\n"; got != want {
		t.Errorf("the tests' list is written as\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(out.String(), "p/b_test.go is a new row: write why its words stay") {
		t.Errorf("the new test file's row is not named: %s", out.String())
	}
}
