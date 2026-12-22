package machine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"
)

// Runnable is whether this user may run a file, as access(2)
// says, not whether any execute bit is set; a folder and a missing file
// never run.
//
// What it costs when this fails: doctor reads a skein only its group may run
// as the installed one, and the plugin's hooks call a binary that refuses.
func TestRunnableIsWhetherThisUserMayRunIt(t *testing.T) {
	t.Parallel()
	if !testkit.KeepsModes(t) {
		t.Skip("needs a file's mode bits to say who may run it, and this system keeps none") //nolint:forbidigo // tests.admission.5: where a file keeps no POSIX mode (Windows runs by a name's ending), no case here can be set up
	}
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"mine": 0o700, "everyone": 0o755, "plain": 0o644, "group-only": 0o610} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, name), mode); err != nil { // past the umask
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"mine": true, "everyone": true, "plain": false, "group-only": false, "missing": false, "": false} {
		if got := Runnable(filepath.Join(dir, name)); got != want {
			t.Errorf("Runnable(%s) = %v, want %v", name, got, want)
		}
	}
}

// OnPATH is exec.LookPath's answer. The program in a later
// entry is found; an empty entry first, with the program in the current
// folder, ends the search as not on PATH (exec.ErrDot), never naming a later
// one.
//
// What it costs when this fails: doctor names a skein PATH would not run,
// or, under a PATH with an empty entry, one from whatever folder it ran in.
func TestOnPATHIsTheStandardLookup(t *testing.T) {
	empty, later, here := t.TempDir(), t.TempDir(), t.TempDir()
	// a program the system runs, named as it names one: skein, or skein.exe
	want := fake.Program(t, later, "skein")
	fake.Program(t, here, "skein")
	t.Setenv("PATH", strings.Join([]string{empty, later}, string(os.PathListSeparator)))
	if got := OnPATH("skein"); got != want {
		t.Errorf("a later entry: OnPATH = %q, want %q", got, want)
	}
	if got := OnPATH("no-such-program"); got != "" {
		t.Errorf("none: OnPATH = %q", got)
	}

	t.Chdir(here)
	t.Setenv("PATH", strings.Join([]string{"", later}, string(os.PathListSeparator)))
	if got := OnPATH("skein"); got != "" {
		t.Errorf("an empty entry first, skein in the current folder: OnPATH = %q, want none", got)
	}
}
