package main

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// writesTheEmbed is each member in ms whose task in taskfile copies the page where the binary
// embeds it (gate embed), which the go members compile in the same fan-out (B-719).
func writesTheEmbed(ms []gatefile.Member, taskfile string) []string {
	var out []string
	for _, m := range ms {
		if strings.Contains(taskBlock(taskfile, m.Run), "{{.GATE}} embed") {
			out = append(out, m.ID)
		}
	}
	return out
}

// Test (B-719): build carries the page through go build's -overlay and writes nothing where
// the binary embeds it. gate embed's copy emptied and refilled internal/surfaces/view/web/dist while
// go-all, vet-cross and the rest compiled the package that embeds it beside build in one
// fan-out, and go read a folder half written; go.mod's ignore cannot help, as the embed reads
// the folder whatever it says.
//
// gate overlay maps each built file to its place under the embed's folder, and takes out a
// file an older embed left there, but its placeholder. A module built with the overlay carries
// the page and the placeholder alone, and its folder on disk is as it was. No member runs gate
// embed; build's go build, and the page check it runs, read the overlay at PAGE, and so do
// .goreleaser.yaml's builds, whose before hook writes it (task release-page). The control puts
// gate embed back in build, and the test names it.
//
// What it costs when this fails: a proof goes red at random on a go member that compiled the
// view while build rewrote its page, or a release ships a skein without its page, as v0.2.3 did.
func TestBuildCarriesThePageThroughAnOverlayAndWritesNothingWhereItIsEmbedded(t *testing.T) {
	t.Parallel()
	// The plant is reached through a link, as /tmp is /private/tmp on a Mac: go reads its own
	// working directory resolved, and the overlay names the files as gate was handed them.
	base := t.TempDir()
	if err := os.Symlink(filepath.Join(base, "real"), filepath.Join(base, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(base, "real"), 0o750); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "link")
	from, to := filepath.Join(dir, "site", "dist"), filepath.Join(dir, "w", "dist")
	for name, text := range map[string]string{
		"site/dist/index.html": "<!doctype html>home\n", "site/dist/project.html": "<!doctype html>project\n",
		"site/dist/_astro/a1.js": "js\n", "w/dist/placeholder.txt": "no page\n", "w/dist/_astro/old.js": "an older embed's\n",
		"go.mod": "module example.com/plant\n\ngo 1.27\n",
		"w/w.go": "// Package w embeds the page.\npackage w\n\nimport \"embed\"\n\n// F is the page.\n//\n//go:embed all:dist\nvar F embed.FS\n",
		"m/m.go": "// Command m lists the page.\npackage main\n\nimport (\n\t\"fmt\"\n\t\"io/fs\"\n\n\t\"example.com/plant/w\"\n)\n\nfunc main() {\n\t_ = fs.WalkDir(w.F, \"dist\", func(p string, d fs.DirEntry, _ error) error {\n\t\tif !d.IsDir() {\n\t\t\tfmt.Println(p)\n\t\t}\n\t\treturn nil\n\t})\n}\n",
	} {
		write(t, dir, name, text)
	}
	file := filepath.Join(dir, "out", "page.overlay.json")
	var so, se bytes.Buffer
	if code := overlay(from, to, file, &lines{w: &so}, &lines{w: &se}); code != 0 {
		t.Fatalf("gate overlay: exit %d\n%s%s", code, so.String(), se.String())
	}
	var o struct{ Replace map[string]string }
	if err := json.Unmarshal([]byte(textOf(t, file)), &o); err != nil {
		t.Fatalf("the overlay does not read: %v\n%s", err, textOf(t, file))
	}
	want := map[string]string{
		filepath.Join(to, "index.html"): filepath.Join(from, "index.html"), filepath.Join(to, "project.html"): filepath.Join(from, "project.html"),
		filepath.Join(to, "_astro", "a1.js"): filepath.Join(from, "_astro", "a1.js"), filepath.Join(to, "_astro", "old.js"): "",
	}
	resolved, err := filepath.EvalSymlinks(to)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range maps.Clone(want) {
		want[filepath.Join(resolved, strings.TrimPrefix(k, to))] = v
	}
	if len(o.Replace) != len(want) {
		t.Errorf("the overlay holds %v, want %v: each file by the path gate was handed and by the resolved one", o.Replace, want)
	}
	for k, v := range want {
		if got, ok := o.Replace[k]; !ok || got != v {
			t.Errorf("the overlay maps %s to %q, want %q", k, got, v)
		}
	}
	bin := filepath.Join(dir, "m-bin")
	if out, code := isolate.Exec(t, dir, nil, "", "go", "build", "-overlay", file, "-o", bin, "./m"); code != 0 {
		t.Fatalf("go build -overlay: exit %d\n%s", code, out)
	}
	out, _ := isolate.Exec(t, dir, nil, "", bin)
	if got := strings.Fields(out); !slices.Equal(got, []string{"dist/_astro/a1.js", "dist/index.html", "dist/placeholder.txt", "dist/project.html"}) {
		t.Errorf("the binary built with the overlay carries %v, want the page and the placeholder alone", got)
	}
	var onDisk []string
	_ = filepath.WalkDir(to, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			rel, _ := filepath.Rel(to, p)
			onDisk = append(onDisk, filepath.ToSlash(rel))
		}
		return nil
	})
	if !slices.Equal(onDisk, []string{"_astro/old.js", "placeholder.txt"}) {
		t.Errorf("the embed's folder holds %v after the overlay and the build, want it as it was", onDisk)
	}
	if code := overlay(filepath.Join(dir, "none"), to, file, &lines{w: io.Discard}, &lines{w: &se}); code != 1 || !strings.Contains(se.String(), "no index.html") {
		t.Errorf("gate overlay with no page built: exit %d, want 1 naming index.html\n%s", code, se.String())
	}

	taskfile, goreleaser := read(t, "Taskfile.yml"), read(t, ".goreleaser.yaml")
	ms, err := gatefile.Members(filepath.Join(root(t), "gate", "members.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := writesTheEmbed(ms, taskfile); len(got) > 0 {
		t.Errorf("%v copy the page where the binary embeds it; build it in through PAGE's overlay", got)
	}
	build := taskBlock(taskfile, "build")
	for _, want := range []string{"{{.GATE}} overlay {{shellQuote .PAGE}}", "go build -overlay {{shellQuote .PAGE}}", "-overlay {{shellQuote .PAGE}} -run '^TestTheCarriedPageHoldsNoAbsoluteURLAndNothingInline$'"} {
		if !strings.Contains(build, want) {
			t.Errorf("build does not run %q:\n%s", want, build)
		}
	}
	if !strings.Contains(taskfile, "  PAGE: '{{.ROOT}}/.tools/page.overlay.json'\n") {
		t.Error("PAGE is not {{.ROOT}}/.tools/page.overlay.json, where .goreleaser.yaml's builds read it")
	}
	for _, want := range []string{"- go tool -modfile=tools/task.mod task release-page\n", "- -overlay=.tools/page.overlay.json\n"} {
		if !strings.Contains(goreleaser, want) {
			t.Errorf(".goreleaser.yaml does not hold %q: a release would ship without its page", strings.TrimSpace(want))
		}
	}
	if b := taskBlock(taskfile, "release-page"); !strings.Contains(b, "{{.GATE}} overlay {{shellQuote .PAGE}}") || !strings.Contains(b, "ci --prefix site") {
		t.Errorf("release-page does not install, build and write the overlay at PAGE:\n%s", b)
	}
	back := regexp.MustCompile(`\{\{\.GATE\}\} overlay \{\{shellQuote \.PAGE\}\} &&`).ReplaceAllString(taskfile, "{{.GATE}} embed &&")
	if got := writesTheEmbed(ms, back); !slices.Contains(got, "build") {
		t.Errorf("the control, gate embed back in build: %v, without build, so the test cannot tell", got)
	}
}
