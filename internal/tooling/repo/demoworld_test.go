package repo

// R7 for the view's demo world and its reference (#580): they show what a
// fleet looks like, so a repo or an org in them must be made up, not taken
// from a real fleet. R7's guard needs a real roster to know the real names,
// and CI has none; this holds the demo data to the made-up shape instead,
// which needs no real name: every repo it names is an acme-... repo, every
// owner folder one of the made-up owners.

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The demo data: the page's world, and the reference that the page is held
// to, which carries the same text.
var demoFiles = []string{
	"site/src/lib/source/demo-world.ts",
	"site/test/reference/view.html",
}

// madeUpOwners are the owner folders a demo path may name, and madeUpBare the
// folders it may name with no repo under them.
var (
	madeUpOwners = []string{"acme", "northwind"}
	madeUpBare   = []string{"acme", "northwind", "visitor"}
)

var (
	// a ticket ref: owner-less repo, #, number
	demoTicket = regexp.MustCompile(`\b([a-z][a-z0-9]*(?:-[a-z0-9]+)*)#[0-9]+`)
	// ~/git-repositories/<owner>/<repo>, with the repo optional
	demoClone = regexp.MustCompile(`(?:git-repositories|repos)/([a-z0-9._-]+)(?:/([A-Za-z0-9._-]+))?`)
	// ~/.superset/worktrees/<repo>/<worktree>
	demoWorktree = regexp.MustCompile(`worktrees/([a-z0-9._-]+)/`)
	// a lead card: ['card', role, what it owns]
	demoOwns = regexp.MustCompile(`\['card','[a-z0-9-]+','([^']*)'\]`)
	// a lowercase hyphenated word, which is how a repo is written
	demoRepoWord = regexp.MustCompile(`\b[a-z][a-z0-9]*(?:-[a-z0-9]+)+\b`)
)

// notMadeUp is what src names as a repo or an owner that is not made up.
func notMadeUp(src string) []string {
	var out []string
	add := func(kind, name string) {
		if s := kind + " " + name; !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, m := range demoTicket.FindAllStringSubmatch(src, -1) {
		if !strings.HasPrefix(m[1], "acme-") {
			add("ticket ref", m[1])
		}
	}
	for _, m := range demoClone.FindAllStringSubmatch(src, -1) {
		owner, repo := m[1], m[2]
		switch {
		case repo == "" && !slices.Contains(madeUpBare, owner):
			add("folder", owner)
		case repo != "" && !slices.Contains(madeUpOwners, owner):
			add("owner", owner)
		case repo != "" && repo != "e2e" && !strings.HasPrefix(repo, "acme-"):
			add("repo", repo)
		}
	}
	for _, m := range demoWorktree.FindAllStringSubmatch(src, -1) {
		if !strings.HasPrefix(m[1], "acme-") {
			add("worktree repo", m[1])
		}
	}
	for _, m := range demoOwns.FindAllStringSubmatch(src, -1) {
		for _, w := range demoRepoWord.FindAllString(m[1], -1) {
			if !strings.HasPrefix(w, "acme-") {
				add("lead card repo", w)
			}
		}
	}
	return out
}

// The demo world and the reference name only made-up repos and owners. The
// check reads the shapes a repo is written in there: a ticket ref, a clone
// or worktree path, and the repos a lead card owns.
//
// What it costs when this fails: the view's demo, which anyone can open,
// names a repo or an org from somebody's real fleet, and R7 fails for any
// roster that uses the same word (#580).
func TestTheDemoWorldNamesOnlyMadeUpRepos(t *testing.T) {
	for _, f := range demoFiles {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if len(demoTicket.FindAllString(src, -1)) == 0 || len(demoClone.FindAllString(src, -1)) == 0 || len(demoOwns.FindAllString(src, -1)) == 0 {
			t.Fatalf("%s: no ticket ref, clone path or lead card was found, so this checked nothing", f)
		}
		for _, why := range notMadeUp(src) {
			t.Errorf("%s names a %s that is not made up: use an acme-... repo", f, why)
		}
	}
}

// The check above, against planted lines: each shape of a repo or an owner
// that is not made up is found, and the made-up shapes pass.
func TestTheDemoGuardFindsWhatItLooksFor(t *testing.T) {
	caught := map[string]string{
		"ticket ref zz-service":   "ticket:'zz-service#12'",
		"owner zzowner":           "wt:'~/git-repositories/zzowner/acme-keys-api'",
		"repo zz-web":             "wt:'~/git-repositories/acme/zz-web'",
		"folder zzfolder":         "wt:'~/git-repositories/zzfolder'",
		"worktree repo zz-model":  "wt:'~/.superset/worktrees/zz-model/process-checker'",
		"lead card repo zz-theme": "x:['card','lead','acme-ui-web, zz-theme']",
	}
	for want, line := range caught {
		if got := notMadeUp(line); len(got) != 1 || !strings.HasSuffix(want, got[0][strings.Index(got[0], " ")+1:]) {
			t.Errorf("%q: found %v, want %s", line, got, want)
		}
	}
	passed := []string{
		"ticket:'acme-keys-api#65', by:'Platform Lead'",
		"wt:'~/git-repositories/northwind/acme-keys-api'",
		"wt:'~/git-repositories/northwind/e2e'",
		"wt:'~/git-repositories/visitor'",
		"wt:'~/.superset/worktrees/acme-stock-api/scout-7c21'",
		"x:['card','lead','acme-ui-web, acme-site-web, the UI developer']",
		"x:['card','reviewer','one branch, for Order-Run Lead']",
		"see #217 and e2e-verifier and re-plan",
	}
	for _, line := range passed {
		if got := notMadeUp(line); len(got) != 0 {
			t.Errorf("%q was refused: %v", line, got)
		}
	}
}
