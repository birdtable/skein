package claude

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/floor"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// managedGolden is the managed file for a roster with no agent in
// bypassPermissions: hooks only from the managed file, telemetry locked off,
// bypass disabled.
const managedGolden = "testdata/managed-settings.golden"

// The managed file is Claude's managed-settings.json for the floor's values,
// as the golden holds it for a roster that keeps bypass off; a roster with
// an agent in bypassPermissions leaves bypass on and changes nothing else;
// and its bytes are the same each time, so a digest says whether an
// installed file is this one. SKEIN_GOLDEN=write rewrites the golden.
//
// What it costs when this fails: a person installs a floor that lets a
// project's hooks run, or turns bypass off under a roster that runs in it,
// or doctor names a different file at every run.
func TestManagedSettings(t *testing.T) {
	t.Parallel()
	v := floor.Values{ManagedHooksOnly: true, TelemetryLocked: true}
	got := ManagedSettings(v)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(managedGolden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(managedGolden)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("the managed file differs from %s:\n%s\nwant:\n%s", managedGolden, got, want)
	}
	if again := ManagedSettings(v); floor.Digest(again) != floor.Digest(got) {
		t.Errorf("two renders of the same values differ:\n%s\n%s", got, again)
	}
	var open map[string]any
	if err := json.Unmarshal(ManagedSettings(floor.Values{ManagedHooksOnly: true, AllowBypass: true, TelemetryLocked: true}), &open); err != nil {
		t.Fatal(err)
	}
	if _, ok := open["permissions"]; ok {
		t.Errorf("a roster that runs in bypassPermissions has it disabled: %v", open)
	}
	if open["allowManagedHooksOnly"] != true || open["env"] == nil {
		t.Errorf("allowing bypass dropped the rest of the floor: %v", open)
	}
}

// The managed file has Claude's admin location for each system it names one
// for, Windows among them, and ManagedPath is this system's.
func TestManagedPath(t *testing.T) {
	t.Parallel()
	for got, want := range map[string]string{
		managed.Darwin:  "/Library/Application Support/ClaudeCode/managed-settings.json",
		managed.Linux:   "/etc/claude-code/managed-settings.json",
		managed.Windows: `C:\Program Files\ClaudeCode\managed-settings.json`,
	} {
		if got != want {
			t.Errorf("the managed file's path is %q, want %q", got, want)
		}
	}
	if here, ok := managed.Here(); !ok || ManagedPath() != here {
		t.Errorf("ManagedPath() = %q, want this system's %q", ManagedPath(), here)
	}
}

// The writer puts the managed file at the path it is given, here a temp
// folder and never the admin location: the golden's bytes, 0644, and the
// same again over itself. A relative path is refused; a folder that is not
// there, or one the person running skein can't read or write, is refused
// with spec.ErrUnwritable, naming the path and what a person does, and
// nothing is written or made there (R6).
//
// What it costs when this fails: a managed file half written, or one only
// its owner reads so the other accounts' sessions run with no floor, or a
// refusal that leaves a person not knowing what to install where.
func TestFloorWrite(t *testing.T) {
	t.Parallel()
	b := ManagedSettings(floor.Values{ManagedHooksOnly: true, TelemetryLocked: true})
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, "managed-settings.json")
	for range 2 {
		if err := (floorCaps{}).WriteManaged(path, b); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	want, _ := os.ReadFile(managedGolden)
	if err != nil || string(got) != string(want) {
		t.Errorf("the written file is not %s: %v\n%s", managedGolden, err, got)
	}
	if !asKept(t, path, 0o644) {
		t.Error("the managed file is not kept as 0644")
	}
	if err := WriteManaged("managed-settings.json", b); err == nil {
		t.Error("a relative path was written")
	}
	missing := filepath.Join(dir, "ClaudeCode", "managed-settings.json")
	if err := WriteManaged(missing, b); !errors.Is(err, spec.ErrUnwritable) || !strings.Contains(err.Error(), missing) {
		t.Errorf("a folder that is not there: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(missing)); err == nil {
		t.Error("the writer made the admin folder")
	}
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	// Where a folder keeps no mode, a folder standing at the file's own path
	// refuses the write instead.
	held := filepath.Join(locked, "managed-settings.json")
	if err := os.Mkdir(held, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	err = WriteManaged(held, b)
	if !errors.Is(err, spec.ErrUnwritable) || !strings.Contains(err.Error(), locked) || !strings.Contains(err.Error(), "admin") || strings.Contains(strings.ToLower(err.Error()), "sudo") {
		t.Errorf("an unreadable folder: %v", err)
	}
	_ = os.Chmod(locked, 0o700)
	if ents, _ := os.ReadDir(locked); len(ents) != 1 {
		t.Errorf("the refused write left %d files, want the one that was there", len(ents))
	}
}

// The writer runs nothing: floor.go imports no package but the renderer's,
// the error words, go-files' write and its appdirs, for the table of one
// path a system, so no command, no runner and no change of a folder's
// rights is in reach, and it names no sudo. A refused
// write is ErrUnwritable for a person to act on, never a raise (R6).
//
// What it costs when this fails: skein runs a command, or asks for root,
// to write machine-wide policy.
func TestFloorWriteRunsNothing(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "floor.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"encoding/json": true, "errors": true, "fmt": true, "io/fs": true, "path/filepath": true,
		"github.com/birdtable/go-files/write": true, "github.com/birdtable/go-files/appdirs": true, "github.com/birdtable/skein/internal/kernel/spec": true,
		"github.com/birdtable/skein/internal/kernel/spec/floor": true}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if !allowed[p] {
			t.Errorf("floor.go imports %s: the floor renders and writes one file, and runs nothing", p)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if ok && lit.Kind == token.STRING && strings.Contains(strings.ToLower(lit.Value), "sudo") {
			t.Errorf("floor.go names sudo: %s", lit.Value)
		}
		return true
	})
}
