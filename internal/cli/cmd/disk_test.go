package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: the disk fills and status and the report
// do not say which agent holds it.
func TestDiskLinesNameFreeSpaceAndEachAgentsLargest(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	at := filepath.Join(state, "acme", "agents", "builder", "tmp", "t.log")
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte("log"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(diskLines(paths.Dirs{State: state}, "acme", false), "\n")
	for _, want := range []string{"free: ", "scratch and tmp, acme: ", "builder: ", "(tmp/t.log "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

// Doctor warns of an agent whose scratch and tmp hold more than machine.toml's [guards]
// limits, and of none where they are unset and it holds little.
//
// What it costs when this fails: a person sets the limit, and doctor never says an agent
// went past it.
func TestDoctorWarnsOfAnAgentPastTheScratchLimits(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	scratch := filepath.Join(d.State, "acme", "agents", "builder-2", "scratch")
	if err := os.MkdirAll(scratch, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(scratch, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	warnings := func() []string {
		var r DoctorReport
		readDisk(d, "", "acme", &r)
		return slices.DeleteFunc(r.Warnings, func(w string) bool { return !strings.Contains(w, "scratch and tmp hold") })
	}
	if warned := warnings(); len(warned) != 0 {
		t.Errorf("no limit set: warned %q", warned)
	}
	if err := os.WriteFile(filepath.Join(d.Config, "machine.toml"), []byte("[guards]\nscratch_warn_files = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if warned := warnings(); len(warned) != 1 || !strings.HasPrefix(warned[0], "builder-2's scratch and tmp hold more than 1 files and folders") {
		t.Errorf("two files past a limit of one: warned %q", warned)
	}
}
