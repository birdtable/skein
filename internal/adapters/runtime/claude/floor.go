package claude

// The policy floor's managed file (D7): the settings Claude
// takes from the machine's managed-settings.json before any of its own,
// which no project, kind or person can lower. That file sits at an admin
// location and sets policy for every Claude session on the machine. skein
// writes it only where machine.toml's [floor] write turns it on (operator,
// 6 Dec), and only where the person running skein may already write
// its folder: it runs no command, asks for no sudo and changes no folder's
// rights (R6). Otherwise a person installs it as admin, from what doctor
// prints. Read 2026-12-04 at code.claude.com/docs/en/settings: managed
// settings, allowManagedHooksOnly, disableBypassPermissionsMode, and env.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/floor"
)

// TelemetryOff is the env the floor locks telemetry with: Claude's own
// usage telemetry off, set in the managed file so no settings file below it
// turns it on again.
var TelemetryOff = map[string]string{"DISABLE_TELEMETRY": "1"} //nolint:gochecknoglobals // a map constant, read by the renderer and its test

// managedFile is the managed file's keys the floor sets, in Claude's names.
type managedFile struct {
	// ManagedHooksOnly is allowManagedHooksOnly: only the managed file's
	// hooks run, never a project's or a person's.
	ManagedHooksOnly bool              `json:"allowManagedHooksOnly,omitempty"`
	Env              map[string]string `json:"env,omitempty"`
	Permissions      *managedPerms     `json:"permissions,omitempty"`
}

// managedPerms are its permissions: bypassPermissions turned off, which
// --permission-mode bypassPermissions cannot turn on again.
type managedPerms struct {
	DisableBypass string `json:"disableBypassPermissionsMode"`
}

// ManagedSettings is the managed file for the floor's values, as a person
// installs it: allowManagedHooksOnly where hooks come only from the managed
// file, telemetry locked off by its env, and bypassPermissions disabled
// unless the roster allows it (an agent of its runs in that mode). Its
// bytes are the same for the same values, so a digest of them
// (floor.Digest) says whether an installed file is this one.
func ManagedSettings(v floor.Values) []byte {
	m := managedFile{ManagedHooksOnly: v.ManagedHooksOnly}
	if v.TelemetryLocked {
		m.Env = TelemetryOff
	}
	if !v.AllowBypass {
		m.Permissions = &managedPerms{DisableBypass: "disable"}
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil { // never: bools, strings and a map of strings always marshal
		return nil
	}
	return append(b, '\n')
}

// managed is where Claude reads the managed file, on each system it names an
// admin location for.
var managed = appdirs.PerSystem{ //nolint:gochecknoglobals // three fixed paths
	Darwin:  "/Library/Application Support/ClaudeCode/managed-settings.json",
	Linux:   "/etc/claude-code/managed-settings.json",
	Windows: `C:\Program Files\ClaudeCode\managed-settings.json`,
}

// ManagedPath is where Claude reads the managed file on the system skein runs
// on, "" on one Claude names no admin location for.
func ManagedPath() string {
	path, _ := managed.Here()
	return path
}

// managedHere is ManagedPath, which this package's tests swap so none reads
// the machine's own file.
var managedHere = ManagedPath //nolint:gochecknoglobals // a test's seam

// WriteManaged writes b at path, an absolute one, in one step (the old file
// or the new, never half of one), 0644 as Claude's managed file is: every
// account's sessions read it. It makes no folder, and where the folder is
// not there or the person running skein can't write it, it writes nothing
// and returns spec.ErrUnwritable, naming the path and what a person does.
// It runs no command and changes no folder's rights (R6).
func WriteManaged(path string, b []byte) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("the managed file's path %q is not absolute", path)
	}
	err := write.File(path, b, write.Shared())
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w: skein may not write %s, and runs nothing to; a person with admin rights installs the file there, as skein doctor prints it", path, spec.ErrUnwritable, filepath.Dir(path))
	}
	return err
}

// floorCaps is the managed file as the runtime registers it
// (spec.FloorRenderer).
type floorCaps struct{}

// ManagedFile is ManagedSettings.
func (floorCaps) ManagedFile(v floor.Values) []byte { return ManagedSettings(v) }

// ManagedAt is ManagedPath.
func (floorCaps) ManagedAt() string { return ManagedPath() }

// WriteManaged is WriteManaged.
func (floorCaps) WriteManaged(path string, b []byte) error { return WriteManaged(path, b) }
