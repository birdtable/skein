package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
)

// DoctorFloor is the roster's policy floor (D7).
type DoctorFloor = plan.PolicyFloor

// rosterFloor is the floor of the roster at file under d on this system,
// nil with no roster or a runtime that keeps no managed file.
func rosterFloor(d paths.Dirs, file string) *DoctorFloor {
	if t := loadedRoster(d, file); t != nil {
		return plan.RosterFloor(t, floorSystem(), writesFloor(d))
	}
	return nil
}

// writesFloor is machine.toml's [floor] write; unread is no.
func writesFloor(d paths.Dirs) bool { mc, _ := machineConfig(d); return mc.WritesFloor() } //nolint:errcheck // unread is no

// floorSteps is init's and a start's floor (operator, 6 Dec): written where
// [floor] write says so, a change in a dry run, and without the key what
// skein would write and where. A file that holds it already is no step. A
// folder skein may not write is a person's.
func floorSteps(f *DoctorFloor) []string {
	if f == nil || f.Path == "" {
		return nil
	}
	if have, err := os.ReadFile(f.Path); err == nil && string(have) == f.Content {
		return nil
	}
	would := fmt.Sprintf("write the %d bytes %s prints to %s", len(f.Content), names.Expand(names.Tool+" {doctor}"), f.Path)
	if !f.Writes {
		con.Info("%s %s", con.Column("floor", 14), con.Note("skein would "+would+"; machine.toml's [floor] write = true lets skein fleet init write it"))
		return nil
	}
	if con.Change("%s", would); con.DryRun() {
		return nil
	}
	if err := f.Writer.WriteManaged(f.Path, []byte(f.Content)); err != nil {
		return []string{"install the policy floor as admin: " + err.Error()}
	}
	return nil
}

// floorSystem is the system the managed file's path is named for, read
// from the login service doctor already knows of: launchd is macOS's,
// systemd Linux's. "" elsewhere.
func floorSystem() string {
	switch {
	case systemdHere:
		return "linux"
	case loginServiceHere:
		return "darwin"
	}
	return ""
}

// printFloor is the floor's line: where the managed file goes, who writes
// it, and what it holds.
func printFloor(f *DoctorFloor) {
	if f == nil {
		return
	}
	line := f.Where(names.Expand(names.Tool + " {init}"))
	switch n := len(f.Bypass); {
	case n == 1:
		line += " · bypassPermissions stays allowed: " + f.Bypass[0] + " runs in it"
	case n > 1:
		line += " · bypassPermissions stays allowed: " + someAgents(f.Bypass) + " run in it"
	}
	con.Log("%s %s", con.Column("floor", 14), con.Note(line))
}

// printFloorFile is the policy file itself, which printFloor's line says is
// below.
func printFloorFile(f *DoctorFloor) {
	if f == nil {
		return
	}
	con.Log("")
	for l := range strings.SplitSeq(strings.TrimSuffix(f.Content, "\n"), "\n") {
		con.Info("%s", l)
	}
}
