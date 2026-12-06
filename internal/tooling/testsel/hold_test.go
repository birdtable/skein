// Package testsel holds which tests the frozen page keeps (#2171, ruling 82):
// the hold set, named once on the browser members' rows of gate/members.yaml.
package testsel

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// The hold set (#2171, ruling 82) is what the frozen page keeps until the
// Astro tree is deleted, and nothing is added to it: the parity stamp of a
// pass in both engines over the frozen reference, the twelve smoke screens,
// the four journeys and the page tests. Each is a row of gate/members.yaml
// with its hold and engines, which task verify prints through gate hold as "hold set: ...", and
// each row's hold is the files on disk: a journey, a smoke picture, a page
// test or a stamped file added or removed without its row reds here.
//
// What it costs when this fails: the frozen page grows a test no one listed,
// or loses one, and verify prints a hold set that is not what it runs.
func TestHoldSet(t *testing.T) {
	t.Parallel()
	root := clone(t)
	text := read(t, root, "gate/members.yaml")
	rows, err := gatefile.Parse(text, "members")
	if err != nil {
		t.Fatal(err)
	}
	hold := map[string][]string{}
	engines := map[string][]string{}
	var ids []string
	for _, r := range rows {
		if r.List("hold") == nil {
			continue
		}
		id := r.Str("id")
		ids = append(ids, id)
		hold[id], engines[id] = r.List("hold"), r.List("engines")
	}
	if want := []string{"page-tests", "parity-stamp", "smoke", "journeys-chromium"}; !slices.Equal(ids, want) {
		t.Fatalf("the hold set's rows are %v, want %v: ruling 82 adds nothing until the Astro tree is deleted", ids, want)
	}

	same(t, "journeys-chromium", hold, stems(t, root, "e2e/journeys", ".spec.ts"), "e2e/journeys/*.spec.ts")
	same(t, "page-tests", hold, without(stems(t, root, "e2e/page", ".mjs"), "run"), "e2e/page/*.mjs but run.mjs")
	same(t, "smoke", hold, screens(t, root), "docs/images/view-<screen>-{light,dark}.png")
	var stamped []string
	for l := range strings.SplitSeq(read(t, root, "site/test/reference/parity.stamp"), "\n") {
		if f := strings.Fields(l); len(f) == 2 && len(f[0]) == 64 {
			stamped = append(stamped, filepath.Base(f[1]))
		}
	}
	same(t, "parity-stamp", hold, stamped, "site/test/reference/parity.stamp's files")
	if n := len(hold["smoke"]); n != 12 {
		t.Errorf("smoke holds %d screens, want the twelve", n)
	}

	for id, want := range map[string][]string{
		"parity-stamp": {"chromium", "webkit"}, "smoke": {"chromium"}, "journeys-chromium": {"chromium"}, "page-tests": {"chromium"},
	} {
		if !slices.Equal(engines[id], want) {
			t.Errorf("%s's engines are %v, want %v", id, engines[id], want)
		}
	}
	if !strings.Contains(read(t, root, "e2e/parity/run.mjs"), `'chromium,webkit'`) {
		t.Error("the full parity no longer runs both engines by default, which the stamp's engines say it does")
	}
	if !strings.Contains(read(t, root, "Taskfile.yml"), "      - '{{.G}} hold'\n") {
		t.Error("task verify does not print the hold set through gate hold, which reads these rows")
	}
}

// same fails when id's hold is not got, the files on disk, in any order.
func same(t *testing.T, id string, hold map[string][]string, got []string, where string) {
	t.Helper()
	want := slices.Sorted(slices.Values(hold[id]))
	got = slices.Sorted(slices.Values(got))
	if !slices.Equal(want, got) {
		t.Errorf("%s holds %v and %s are %v: a file was added or removed without its row in gate/members.yaml", id, want, where, got)
	}
}

// stems is the names in dir that end in ext, without it.
func stems(t *testing.T, root, dir, ext string) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if n, ok := strings.CutSuffix(e.Name(), ext); ok && !e.IsDir() {
			out = append(out, n)
		}
	}
	return out
}

// screens is each smoke screen with a picture in docs/images, failing one
// with only one of its two themes.
func screens(t *testing.T, root string) []string {
	t.Helper()
	themes := map[string][]string{}
	pic := regexp.MustCompile(`^view-(.+)-(light|dark)\.png$`)
	es, err := os.ReadDir(filepath.Join(root, "docs", "images"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if m := pic.FindStringSubmatch(e.Name()); m != nil {
			themes[m[1]] = append(themes[m[1]], m[2])
		}
	}
	var out []string
	for s, th := range themes {
		if len(th) != 2 {
			t.Errorf("docs/images holds %s in %v only, want light and dark", s, th)
		}
		out = append(out, s)
	}
	return out
}

func without(xs []string, x string) []string {
	return slices.DeleteFunc(xs, func(s string) bool { return s == x })
}

// clone is the repo's root, where gate/, e2e/ and docs/ are.
func clone(t *testing.T) string {
	t.Helper()
	r, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
