package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// osfilesRun runs osfiles over a made-up module at root, whose go list says what each system
// leaves out (dir|files, as go list's format does), with rows as the exemptions' paths.
func osfilesRun(t *testing.T, left map[string]string, rows ...string) (int, string) {
	t.Helper()
	root := isolate.TempDir(t)
	var ex strings.Builder
	ex.WriteString("exemptions:\n")
	for _, r := range rows {
		ex.WriteString("  - id: x\n    rule: arch.ports.24\n    path: " + r + "\n    reason: \"r\"\n")
	}
	file := filepath.Join(root, "exemptions.yaml")
	if err := os.WriteFile(file, []byte(ex.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	list := func(goos string) ([]byte, error) {
		return []byte(strings.ReplaceAll(left[goos], "ROOT", filepath.ToSlash(root))), nil
	}
	var out, errs bytes.Buffer
	code := osfiles(root, list, file, []string{"linux", "windows"}, &lines{w: &out}, &lines{w: &errs})
	return code, out.String() + errs.String()
}

// A Go file the build keeps on one system and leaves out on another names a system, in its file
// name or on a //go:build line, and wants its row in gate/exemptions.yaml; a file built
// on no system, for cgo or a tag, is not that; a row spares the file it names.
//
// What it costs when this fails: a file that names a system lands on a branch push unseen and
// waits for the drain's os-code scan, or a cgo file is held to a row it cannot have.
func TestAGoFileThatDiffersBySystemWantsItsRow(t *testing.T) {
	t.Parallel()
	differs := map[string]string{"linux": "ROOT/pkg|a_linux.go b.go \n", "windows": "ROOT/pkg|a_windows.go b.go \n"}
	code, out := osfilesRun(t, differs)
	if code != 1 || !strings.Contains(out, "pkg/a_windows.go: built on windows") || !strings.Contains(out, "pkg/a_linux.go: built on linux") {
		t.Errorf("exit %d, want 1 naming a_windows.go and a_linux.go:\n%s", code, out)
	}
	if strings.Contains(out, "b.go") {
		t.Errorf("b.go is built on every system and is no file of a system:\n%s", out)
	}
	if code, out := osfilesRun(t, differs, "pkg/a_windows.go", "pkg/a_linux.go"); code != 0 {
		t.Errorf("with a row for each, exit %d:\n%s", code, out)
	}
	if code, out := osfilesRun(t, differs, "pkg/a_windows.go"); code != 1 || strings.Contains(out, "a_windows.go") {
		t.Errorf("with a row for a_windows.go alone, exit %d and its file still named:\n%s", code, out)
	}
}

// A package whose every file is for one system is not listed for the others at all, and is still
// the file that differs by system: it is named from the system that lists it.
func TestAPackageOfOneSystemAloneWantsItsRow(t *testing.T) {
	t.Parallel()
	only := map[string]string{"linux": "", "windows": "ROOT/zzprobe|a_windows.go \n"}
	code, out := osfilesRun(t, only)
	if code != 1 || !strings.Contains(out, "zzprobe/a_windows.go: built on windows") {
		t.Errorf("exit %d, want 1 naming zzprobe/a_windows.go:\n%s", code, out)
	}
	if code, out := osfilesRun(t, only, "zzprobe/a_windows.go"); code != 0 {
		t.Errorf("with its row, exit %d:\n%s", code, out)
	}
}

// go list failing for a system is the check's own failure, naming the system, not a green.
func TestOsfilesFailsWhenGoListDoes(t *testing.T) {
	t.Parallel()
	var errs bytes.Buffer
	file := filepath.Join(isolate.TempDir(t), "exemptions.yaml")
	if err := os.WriteFile(file, []byte("exemptions:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := func(string) ([]byte, error) { return []byte("no go here"), errors.New("exit status 1") }
	if code := osfiles(".", broken, file, []string{"linux"}, &lines{w: &bytes.Buffer{}}, &lines{w: &errs}); code != 1 || !strings.Contains(errs.String(), "go list for linux") {
		t.Errorf("exit %d, %q", code, errs.String())
	}
}
