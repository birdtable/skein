package repo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// #3466: the hook runs on every tool call of every agent, so its link unit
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
			t.Errorf("%s: the hook links %s, through %s: the hook's link unit takes no Charm module and no go-console package but shell (#3466)",
				goos, bad, strings.Join(chainTo(imports, units, bad), " -> "))
		}
	}
}

// notInTheHook is every package of imports the hook may not link, sorted.
func notInTheHook(imports map[string][]string) []string {
	var bad []string
	for p := range imports {
		if strings.HasPrefix(p, "charm.land/") || strings.HasPrefix(p, "github.com/charmbracelet/") ||
			(strings.HasPrefix(p, "github.com/birdtable/go-console") && p != "github.com/birdtable/go-console/shell") {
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
