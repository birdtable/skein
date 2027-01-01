package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fourCgo is the four programs a person's build makes, each with its CGO_ENABLED.
func fourCgo() map[string]string {
	return map[string]string{"skein": "0", "skein-hook": "0", "skein-engine": "0", "skein-database": "1"}
}

// fourPrograms is a plant whose cmd folder holds the four, each a main that says its stamp and
// whether it was built with cgo, and whose build is a full member, as the clone's is.
func fourPrograms(t *testing.T) plant {
	t.Helper()
	files := map[string]string{"go.mod": "module example.com/four\n\ngo 1.27\n"}
	for name := range fourCgo() {
		files["cmd/"+name+"/main.go"] = `package main

import (
	"fmt"
	"runtime/debug"
)

var version, commit string

func main() {
	cgo := ""
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, s := range b.Settings {
			if s.Key == "CGO_ENABLED" {
				cgo = s.Value
			}
		}
	}
	fmt.Println("` + name + `", version, commit != "", "cgo="+cgo)
}
`
	}
	p := newPlant(t, spec{members: member("build", "pre-push", 1, ", full: true"), budgets: limit("build", 600), files: files})
	commitAll(t, p.dir, "the four programs")
	return p
}

// says is what each of the four in dir answers, by name, and holds none that is not there.
func says(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for name := range fourCgo() {
		bin, err := exec.LookPath(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if out, code := isolate.Exec(t, dir, nil, "", bin); code == 0 {
			got[name] = strings.TrimSpace(out)
		}
	}
	return got
}

// Test: on a branch, task install builds skein, skein-hook, skein-engine and skein-database with
// one stamp, skein-database alone with cgo, and puts all four in $GOBIN; task clean then removes
// the four from the clone and nothing else. A build that fails fails the install, which replaces
// no program. In a tier, whose run judges it, the same member is skipped on a branch.
//
// What it costs when this fails: a person's install puts a new skein beside an old Engine, or
// beside none, or says it is done having built nothing.
func TestInstallBuildsTheFourProgramsWithOneStamp(t *testing.T) {
	t.Parallel()
	p, bin := fourPrograms(t), isolate.TempDir(t)
	to := "GOBIN=" + filepath.ToSlash(bin)
	if out, code := p.run(t, nil, "build", "JUDGED=1", "BASE=HEAD"); code != 0 || len(says(t, p.dir)) != 0 {
		t.Fatalf("a tier's build on a branch: exit %d, built %v, want it skipped\n%s", code, says(t, p.dir), out)
	}
	if out, code := p.run(t, nil, "install", "VERSION=v9.8.7", "BASE=HEAD", to); code != 0 {
		t.Fatalf("task install: exit %d\n%s", code, out)
	}
	want := map[string]string{}
	for name, cgo := range fourCgo() {
		want[name] = name + " v9.8.7 true cgo=" + cgo
	}
	same := func(when string) {
		t.Helper()
		got := says(t, bin)
		for name, w := range want {
			if got[name] != w {
				t.Errorf("%s, the installed %s says %q, want %q", when, name, got[name], w)
			}
		}
	}
	same("after an install")

	broken := filepath.Join(p.dir, filepath.FromSlash("cmd/skein-hook/main.go"))
	if err := os.WriteFile(broken, []byte("package main\n\nfunc main() { no }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := p.run(t, nil, "install", "VERSION=v9.9.9", "BASE=HEAD", to); code == 0 {
		t.Errorf("task install with a program that does not build: exit 0\n%s", out)
	}
	same("after an install whose build failed")

	if out, code := p.run(t, nil, "clean"); code != 0 || len(says(t, p.dir)) != 0 {
		t.Errorf("task clean: exit %d, left %v\n%s", code, says(t, p.dir), out)
	}
	if out, code := p.run(t, nil, "clean"); code != 0 {
		t.Errorf("task clean with nothing to remove: exit %d\n%s", code, out)
	}
	if textOf(t, filepath.Join(p.dir, "go.mod")) == "" {
		t.Error("task clean removed a file that is no program of task build's")
	}
}

// Test: gate remove goes past a path it cannot remove, says which, and exits 1.
//
// What it costs when this fails: task clean says it is done with a program still there.
func TestRemoveSaysWhatItCouldNot(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	write(t, filepath.Join(dir, "full"), "kept", "kept\n")
	write(t, dir, "skein", "a program\n")
	var e bytes.Buffer
	code := remove([]string{filepath.Join(dir, "full"), filepath.Join(dir, "gone"), filepath.Join(dir, "skein")}, &lines{w: &e})
	if code != 1 || strings.Count(e.String(), "\n") != 1 || !strings.Contains(e.String(), "full") {
		t.Errorf("remove of a folder with a file in it, a path not there and a file: exit %d, said %q, want 1 and the folder alone", code, e.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "skein")); !os.IsNotExist(err) {
		t.Errorf("the file after the folder: %v, want it removed", err)
	}
}
