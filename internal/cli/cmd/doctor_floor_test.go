package cmd

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/domain/roster/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/floor"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// doctor prints the roster's policy floor for a person to install: the
// admin path on this system and the managed file, bypass disabled unless an
// agent of the roster runs in bypassPermissions, and that skein writes none.
// With no roster there is no floor to print.
//
// What it costs when this fails: a person installs a floor that turns bypass
// off under a roster that runs in it, or none at all, since nothing says
// where it goes.
func TestDoctorPrintsTheFloorForAPersonToInstall(t *testing.T) { //nolint:paralleltest // serial: it swaps loginServiceHere, and newProject sets the environment
	swap(t, &loginServiceHere, false) // a system with no login service names its file too, as Windows
	f := rosterFloor(envDirs(t), newProject(t, fmt.Sprintf(twoAgents, 2)).file)
	if f == nil || f.Path != claude.ManagedPath() || len(f.Bypass) > 0 {
		t.Fatalf("the floor of a roster with no agent in bypass mode: %+v", f)
	}
	if f.Content != string(claude.ManagedSettings(contract.FloorOf(false).Values)) {
		t.Errorf("the floor's content is not the managed file of a roster that keeps bypass off:\n%s", f.Content)
	}
	out, _ := capture(t, func() int { printDoctor(DoctorReport{Floor: f}); return 0 })
	says(t, "doctor", out, "skein writes none: a person installs the file below as admin at "+claude.ManagedPath(),
		`"disableBypassPermissionsMode": "disable"`, `"allowManagedHooksOnly": true`)

	b := rosterFloor(envDirs(t), newProject(t, bypassRoster()).file)
	if b == nil || !slices.Equal(b.Bypass, []string{"hub"}) || strings.Contains(b.Content, "disableBypassPermissionsMode") {
		t.Errorf("the floor of a roster whose hub runs in bypassPermissions: %+v", b)
	}
	out, _ = capture(t, func() int { printDoctor(DoctorReport{Floor: b}); return 0 })
	says(t, "doctor", out, "bypassPermissions stays allowed: hub runs in it")

	if got := rosterFloor(envDirs(t), ""); got != nil {
		t.Errorf("no roster has a floor: %+v", got)
	}
}

// floorRecorder is a runtime's managed-file writer that records each write
// and answers err.
type floorRecorder struct {
	wrote []string
	err   error
}

func (*floorRecorder) ManagedFile(floor.Values) []byte { return nil }
func (*floorRecorder) ManagedAt() string               { return "" }
func (r *floorRecorder) WriteManaged(path string, _ []byte) error {
	r.wrote = append(r.wrote, path)
	return r.err
}

// setup writes the policy floor only where machine.toml's [floor] write
// turns it on (operator, 6 Dec: "build the managed-settings writer OFF by
// default, turned on per machine by a machine.toml key. Without the key,
// skein reports what it would write and where."): without it, it says what
// it would write and where and writes nothing; with it a dry run shows the
// write as a change, a real one writes, and a write refused as unwritable is a
// person's step. Doctor says who writes it.
//
// What it costs when this fails: skein writes machine-wide policy on a
// machine whose person never turned it on, or a refusal nobody sees.
func TestSetupWritesTheFloorOnlyWhereMachineTomlSaysSo(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment, and it swaps the dry run
	newProject(t, fmt.Sprintf(twoAgents, 2))
	if writesFloor(envDirs(t)) {
		t.Error("no machine.toml turned the writer on")
	}
	writeFile(t, filepath.Join(envDirs(t).Config, "machine.toml"), "[floor]\nwrite = true\n")
	if !writesFloor(envDirs(t)) {
		t.Error("[floor] write = true left the writer off")
	}
	path := filepath.Join(isolate.TempDir(t), "managed-settings.json")
	r := &floorRecorder{}
	f := &DoctorFloor{Path: path, Content: "{}\n", Writer: r}
	dryRun(t, false)
	out, _ := capture(t, func() int { return len(floorSteps(f)) })
	says(t, "setup", out, "skein would write the 3 bytes", "to "+path, "[floor] write = true lets skein fleet init write it")
	if l := strings.TrimSpace(out); strings.HasSuffix(l, "--apply") {
		t.Errorf("the floor's line ends as an apply line does, so a dry run's hint is taken for it: %s", l)
	}
	f.Writes = true
	con.SetDryRun(true)
	out, _ = capture(t, func() int { return len(floorSteps(f)) })
	says(t, "setup", out, "would write", "the 3 bytes", path)
	if len(r.wrote) != 0 {
		t.Fatalf("written without [floor] write or in a dry run: %v", r.wrote)
	}
	con.SetDryRun(false)
	if steps := floorSteps(f); len(steps) != 0 || !slices.Equal(r.wrote, []string{path}) {
		t.Errorf("an applied setup with [floor] write: steps %v, wrote %v", steps, r.wrote)
	}
	r.err = fmt.Errorf("%s: %w: a person with admin rights installs it", path, spec.ErrUnwritable)
	if steps := floorSteps(f); len(steps) != 1 || !strings.Contains(steps[0], "install the policy floor as admin") || !strings.Contains(steps[0], path) {
		t.Errorf("a refused write is no person's step: %v", steps)
	}
	writeFile(t, path, "{}\n")
	if out, _ := capture(t, func() int { return len(floorSteps(f)) }); out != "" || len(r.wrote) != 2 {
		t.Errorf("a floor that is there already is said or written again: %q, %v", out, r.wrote)
	}
	if got := floorSteps(&DoctorFloor{Writes: true, Writer: r}); got != nil || len(r.wrote) != 2 {
		t.Errorf("a floor with no admin location here was written: %v %v", got, r.wrote)
	}
	out, _ = capture(t, func() int { printFloor(f); return 0 })
	says(t, "doctor", out, "skein fleet init writes the file below at "+path)
}
