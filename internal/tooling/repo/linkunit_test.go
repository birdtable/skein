package repo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The hook runs on every tool call of every agent, so its link unit
// stays lean: no Charm module (charm.land, github.com/charmbracelet) and no
// go-console package but its shell quoting, which imports only the standard
// library (internal/jobs takes it). The terminal app gets the Charm family
// through go-console, under internal/surfaces/tui, and the hook links none of
// it. The units are internal/hook, what `skein hook claude <event>` runs, and
// cmd/skein-hook once #969 makes it, read for linux, darwin and windows.
//
// What it costs when this fails: every hook call of every agent loads the
// terminal app's libraries, and the hook's edge grows with each screen.
func TestLinkUnitOfTheHookLinksNoCharm(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	units := []string{"./internal/hook"}
	if _, err := os.Stat(filepath.Join(root, "cmd", "skein-hook")); err == nil {
		units = append(units, "./cmd/skein-hook")
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		args := append([]string{"list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}"}, units...)
		out, err := goCommandEnv(root, []string{"GOOS=" + goos, "CGO_ENABLED=0"}, args...)
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		imports := map[string][]string{}
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			if f := strings.Fields(line); len(f) > 0 {
				imports[f[0]] = f[1:]
			}
		}
		for _, bad := range notInTheHook(imports) {
			t.Errorf("%s: the hook links %s, through %s: the hook's link unit takes no Charm module and no go-console package",
				goos, bad, strings.Join(chainTo(imports, units, bad), " -> "))
		}
	}
}

// notInTheHook is every package of imports the hook may not link, sorted.
func notInTheHook(imports map[string][]string) []string {
	var bad []string
	for p := range imports {
		if strings.HasPrefix(p, "charm.land/") || strings.HasPrefix(p, "github.com/charmbracelet/") ||
			strings.HasPrefix(p, "github.com/birdtable/go-console") {
			bad = append(bad, p)
		}
	}
	slices.Sort(bad)
	return bad
}

// No program of skein's links a Markdown renderer. glamour, with chroma, goldmark and bluemonday
// behind it, builds its tables as a program starts, used or not: linked through the terminal app
// it cost skein-engine 5.7 MB resident at rest and each skein command 11 ms. The plant is a list
// that names one, which has to be seen red.
//
// What it costs when this fails: every command starts at half the speed, and the Engine holds
// megabytes for a renderer nobody has asked to draw.
func TestTheProgramsLinkNoMarkdownRenderer(t *testing.T) {
	t.Parallel()
	units := []string{"./cmd/skein", "./cmd/skein-engine", "./cmd/skein-hook"}
	args := append([]string{"list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}"}, units...)
	out, err := goCommandEnv(filepath.Join("..", "..", ".."), []string{"CGO_ENABLED=0"}, args...)
	if err != nil {
		t.Fatal(err)
	}
	imports := map[string][]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			imports[f[0]] = f[1:]
		}
	}
	for _, bad := range markdownRenderers(imports) {
		t.Errorf("a program links %s, through %s: it builds its tables at every start",
			bad, strings.Join(chainTo(imports, units, bad), " -> "))
	}
	plant := map[string][]string{"fmt": nil, "charm.land/glamour/v2": nil, "github.com/yuin/goldmark/ast": nil, "github.com/yuin/goldmarkx": nil}
	if got := markdownRenderers(plant); len(got) != 2 {
		t.Errorf("a list naming glamour and goldmark found %v", got)
	}
}

// markdownRenderers is every package of imports that is a Markdown renderer's or one it stands
// on, sorted.
func markdownRenderers(imports map[string][]string) []string {
	banned := []string{"charm.land/glamour", "github.com/charmbracelet/glamour", "github.com/alecthomas/chroma", "github.com/yuin/goldmark", "github.com/microcosm-cc/bluemonday"}
	var bad []string
	for p := range imports {
		if slices.ContainsFunc(banned, func(b string) bool { return p == b || strings.HasPrefix(p, b+"/") }) {
			bad = append(bad, p)
		}
	}
	slices.Sort(bad)
	return bad
}

// chainTo is a shortest import chain from one of units to want, read from
// go list's packages: the path that names who brought want in.
func chainTo(imports map[string][]string, units []string, want string) []string {
	from := map[string]string{}
	var queue []string
	for p := range imports {
		for _, u := range units {
			if strings.HasSuffix(p, strings.TrimPrefix(u, ".")) {
				from[p], queue = "", append(queue, p)
			}
		}
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if p == want {
			var chain []string
			for ; p != ""; p = from[p] {
				chain = append([]string{p}, chain...)
			}
			return chain
		}
		for _, q := range imports[p] {
			if _, seen := from[q]; !seen {
				from[q], queue = p, append(queue, q)
			}
		}
	}
	return []string{want}
}
