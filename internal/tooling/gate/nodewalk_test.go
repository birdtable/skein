package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// nodeLine is a Taskfile line that runs npm or node; nodeDir the folder it works
// in, by npm's --prefix, astro's --root or a cd.
var (
	nodeLine = regexp.MustCompile(`\b(npm|node|NPM)\b`)
	nodeDir  = regexp.MustCompile(`(?:--prefix|--root|\bcd) ([a-z0-9][a-z0-9._-]*)`)
)

// nodeFolders is each folder npm installs into, by its package-lock.json in
// tracked, and each folder a node command in taskfile works in, sorted, once each.
func nodeFolders(taskfile string, tracked []string) []string {
	var out []string
	for _, f := range tracked {
		if path := filepath.ToSlash(f); filepath.Base(path) == "package-lock.json" {
			out = append(out, filepath.Dir(path))
		}
	}
	for l := range strings.SplitSeq(taskfile, "\n") {
		if nodeLine.MatchString(l) {
			for _, m := range nodeDir.FindAllStringSubmatch(l, -1) {
				out = append(out, m[1])
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// walkers is each task in taskfile whose own lines run something over ./...,
// a go command or a var that runs one, for a failure to name.
func walkers(taskfile string) []string {
	var out []string
	_, body, _ := strings.Cut(taskfile, "\ntasks:\n")
	names, chunks := taskHead.FindAllStringSubmatch(body, -1), taskHead.Split(body, -1)[1:]
	for i, chunk := range chunks {
		if strings.Contains(chunk, "./...") || anchorVars.MatchString(chunk) && strings.Contains(chunk, "*select") {
			out = append(out, names[i][1])
		}
	}
	return out
}

// goIgnores is the folders go.mod's ignore directive names, as go reads it.
func goIgnores(t *testing.T) []string {
	t.Helper()
	out, code := isolate.Exec(t, root(t), nil, "", "go", "mod", "edit", "-json")
	if code != 0 {
		t.Fatalf("go mod edit -json: exit %d\n%s", code, out)
	}
	var m struct{ Ignore []struct{ Path string } }
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("go mod edit -json: %v\n%s", err, out)
	}
	var dirs []string
	for _, i := range m.Ignore {
		dirs = append(dirs, strings.TrimPrefix(i.Path, "./"))
	}
	return dirs
}

// walk runs go list ./... in a module of the test's own whose go.mod ignores
// ignores, with each of folders holding a node_modules go cannot open, as one
// is while npm ci removes it. It is what go printed and its exit.
func walk(t *testing.T, folders, ignores []string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	goVersion := strings.TrimPrefix(regexp.MustCompile(`(?m)^go \S+`).FindString(read(t, "go.mod")), "go ")
	mod := "module example.com/plant\n\ngo " + goVersion + "\n"
	for _, i := range ignores {
		mod += "\nignore ./" + i + "\n"
	}
	write(t, dir, "go.mod", mod)
	write(t, dir, "a/a.go", "// Package a is the plant's one package.\npackage a\n")
	for _, f := range folders {
		nm := filepath.Join(dir, filepath.FromSlash(f), "node_modules")
		write(t, nm, "x/package.json", "{}\n")
		if err := os.Chmod(nm, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(nm, 0o700) })
	}
	return isolate.Exec(t, dir, nil, "", "go", "list", "./...")
}

// Test (25q's proof 2, at 6bbcdde8): no go command over ./... reads a folder npm
// writes. vet-cross went red in 5 s on "pattern ./...: open
// site/node_modules/axobject-query: no such file or directory": go build and vet
// walked ./... while web-install's npm ci rewrote site/node_modules beside them in
// proof-mac's fan-out, and go-all, linked-tmp, lint, vuln, fuzz and the select
// vars' go list and gta walk it too. deps: [web-install] cannot order the walks a
// task's sh: vars make, which go-task runs before its deps, so go.mod ignores the
// folders: go never opens an ignored one. Every folder with a package-lock.json,
// every folder the Taskfile runs npm or node in, goreleaser's dist, which
// smoke-install's --clean rewrites in the release tier, and dist, where release-package
// writes, is ignored, by go.mod or by a name go never walks (a leading dot); go list ./... in
// a module whose go.mod ignores them, each holding a node_modules go cannot open,
// passes. The control drops each ignore of such a folder in turn, and go list fails on
// its folder; a folder go.mod ignores for another reason has no node_modules to show.
//
// What it costs when this fails: a proof or a full push goes red at random on a
// member that walked ./... while npm ci ran, and the tree is sent back for a fault
// it does not have.
func TestNoGoWalkOverTheModuleReadsAFolderNpmWrites(t *testing.T) {
	t.Parallel()
	taskfile := read(t, "Taskfile.yml")
	tracked, code := isolate.Exec(t, root(t), nil, "", "git", "ls-files")
	if code != 0 {
		t.Fatalf("git ls-files: exit %d\n%s", code, tracked)
	}
	folders, ignores := nodeFolders(taskfile, strings.Split(tracked, "\n")), goIgnores(t)
	// goreleaser's dist, which smoke-install's --clean removes and writes again in the release tier
	dist := "dist"
	if m := regexp.MustCompile(`(?m)^dist: *(\S+)`).FindStringSubmatch(read(t, ".goreleaser.yaml")); m != nil {
		dist = strings.TrimPrefix(m[1], "./")
	}
	folders = append(folders, dist, "dist")
	if !slices.Contains(folders, "site") || !slices.Contains(folders, "e2e") {
		t.Fatalf("the folders npm writes are %q, without site and e2e: update nodeFolders", folders)
	}
	ignored := func(f string) bool {
		// go skips a folder whose name starts with a dot or an underscore, whatever go.mod says
		if slices.ContainsFunc(strings.Split(f, "/"), func(e string) bool { return strings.HasPrefix(e, ".") || strings.HasPrefix(e, "_") }) {
			return true
		}
		return slices.ContainsFunc(ignores, func(i string) bool { return f == i || strings.HasPrefix(f, i+"/") })
	}
	for _, f := range folders {
		if !ignored(f) {
			t.Errorf("go.mod does not ignore %s, a folder npm writes: go over ./... in %s reads it while npm ci rewrites it", f, strings.Join(walkers(taskfile), ", "))
		}
	}
	if out, code := walk(t, folders, ignores); code != 0 || strings.TrimSpace(out) != "example.com/plant/a" {
		t.Errorf("go list ./... with go.mod's ignores %q over %q, each node_modules unreadable: exit %d, want the plant's one package:\n%s", ignores, folders, code, out)
	}
	for _, drop := range ignores {
		if !slices.Contains(folders, drop) {
			continue // ignored for another reason, as internal/tooling/differential is (#1573): no npm under it
		}
		rest := slices.DeleteFunc(slices.Clone(ignores), func(i string) bool { return i == drop })
		if out, code := walk(t, folders, rest); code == 0 || !strings.Contains(out, drop+"/node_modules") {
			t.Errorf("the control, go.mod without ignore ./%s: go list ./... exit %d, want a failure naming %s/node_modules, so the test cannot tell the ignore from its absence:\n%s", drop, code, drop, out)
		}
	}
}

// oldFmt is fmt as it ran at proof 4: hatch fmt's gofmt -l . over the tree.
const oldFmt = "  fmt:\n    desc: gofmt over the module (hatch fmt)\n    vars: *tools\n    cmds: [{task: member, vars: {ID: fmt, CMD: '{{.HATCH}} fmt --dir .'}}]\n"

// withOldFmt is an edit of the Taskfile that puts oldFmt back in fmt's place, for a control.
func withOldFmt(t *testing.T) func(string) string {
	t.Helper()
	return func(s string) string {
		i, j := strings.Index(s, "  fmt:\n"), strings.Index(s, "\n  secrets-staged:\n")
		if i < 0 || j < i {
			t.Fatal("no fmt task before secrets-staged for the control to replace: update the control")
		}
		return s[:i] + oldFmt + s[j+1:]
	}
}

// fmtRun runs the fmt member in a plant of the clone's Taskfile, edited by edit, holding a
// tracked a/a.go of text a and a tracked b/b.go the work tree has deleted, with site/ and e2e/
// each holding an untracked node_modules go cannot open, as one is while npm ci removes it.
// It is the member's exit and what the run printed.
func fmtRun(t *testing.T, edit func(string) string, a string) (string, string) {
	t.Helper()
	p := newPlant(t, spec{edit: edit, members: member("fmt", "pre-commit", 1, ""), budgets: limit("fmt", 30),
		files: map[string]string{"a/a.go": a, "b/b.go": "// Package b is gone from the work tree.\npackage b\n"}})
	commitAll(t, p.dir, "the plant")
	if err := os.Remove(filepath.Join(p.dir, "b", "b.go")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"site", "e2e"} {
		nm := filepath.Join(p.dir, f, "node_modules")
		write(t, nm, "x/x.go", "package x\n")
		if err := os.Chmod(nm, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(nm, 0o700) }) // the test's own folder, given back to TempDir's removal
	}
	out, _ := p.run(t, nil, "fmt")
	return strings.TrimSpace(p.result("fmt.rc")), out
}

// Test (25q's proof 4, at 5d6490e2): fmt reads the tracked Go files alone, so it never opens
// site/ or e2e/. hatch fmt's gofmt -l . walked the tree and stopped on "open
// site/node_modules/@emmetio: no such file or directory", a folder web-install's npm ci had
// just removed beside it in the fan-out. With each node_modules unreadable and a tracked file
// the work tree deleted, fmt is green on formatted files and red naming a tracked file gofmt
// would change. The control puts hatch fmt back, and it goes red on the node_modules it opens.
//
// What it costs when this fails: a proof's or a push's fmt goes red at random on a folder npm
// is writing, and the tree is sent back for a fault it does not have.
func TestFmtReadsTheTrackedGoFilesAloneAndNeverAFolderNpmWrites(t *testing.T) {
	t.Parallel()
	const formatted, unformatted = "// Package a is the plant's.\npackage a\n\n// F is one.\nfunc F() {}\n", "package a\nfunc  F( ) {}\n"
	if rc, out := fmtRun(t, nil, formatted); rc != "0" {
		t.Errorf("fmt over formatted tracked files, node_modules unreadable and a tracked file deleted: exit %q, want 0\n%s", rc, out)
	}
	if rc, out := fmtRun(t, nil, unformatted); rc != "1" || !strings.Contains(out, "a/a.go") {
		t.Errorf("fmt over a tracked file gofmt would change: exit %q, want 1 naming a/a.go\n%s", rc, out)
	}
	if rc, out := fmtRun(t, withOldFmt(t), formatted); rc == "0" || !strings.Contains(out, "node_modules") {
		t.Errorf("the control, hatch fmt over the tree: exit %q, want a red on the node_modules it opens, so the test cannot tell the fix from its absence\n%s", rc, out)
	}
}
