// Package paths is where skein keeps its own files: Dirs, its folders, and
// each agent's binding and scratch under them. It
// is the kernel's (L0), so every layer may name a path through
// it. Where Claude keeps its files is the runtime's, never here (P12).
package paths

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
)

// ErrNoState is a binding asked of Dirs whose state folder was not read.
var ErrNoState = errors.New("skein's state folder is not known")

// safeName is a project's or an agent's name as skein.toml allows it, so a
// name from the environment cannot reach outside the state folder.
var safeName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// IsName is whether s is a project's or an agent's name as skein.toml
// allows it.
func IsName(s string) bool { return safeName.MatchString(s) }

// AgentIn is the agent's folder under the state folder state, as Dirs.Agent
// has it. A state folder not read ("") is refused: a path under the working
// folder is no one's.
func AgentIn(state, project, agent string) (string, error) {
	if !safeName.MatchString(project) || !safeName.MatchString(agent) {
		return "", fmt.Errorf("%q and %q are not a project and an agent skein.toml allows", project, agent)
	}
	if state == "" {
		return "", ErrNoState
	}
	return filepath.Join(state, project, "agents", agent), nil
}

// MachineScope is the folder under the state folder that is the machine's
// and no project's: the spool and the registry name it through this.
const MachineScope = "_machine"

// FleetDatabase is fleet's own database, <state>/<fleet>/fleet.duckdb,
// beside its ledger: one per fleet, so no read crosses fleets.
func (d Dirs) FleetDatabase(fleet string) (string, error) { return d.inFleet(fleet, "fleet.duckdb") }

// LastRound is the file that keeps when fleet's worker last finished a
// round, <state>/<fleet>/last-round: the Engine's worker writes it and
// status reads it.
func (d Dirs) LastRound(fleet string) (string, error) { return d.inFleet(fleet, "last-round") }

// inFleet is name in fleet's own folder of the state folder.
func (d Dirs) inFleet(fleet, name string) (string, error) {
	if !safeName.MatchString(fleet) {
		return "", fmt.Errorf("%q is not a project skein.toml allows", fleet)
	}
	if d.State == "" {
		return "", ErrNoState
	}
	return filepath.Join(d.State, fleet, name), nil
}

// MachineDatabase is the machine's own database,
// <state>/_machine/machine.duckdb, which holds no fleet's rows.
func (d Dirs) MachineDatabase() (string, error) {
	if d.State == "" {
		return "", ErrNoState
	}
	return filepath.Join(d.State, MachineScope, "machine.duckdb"), nil
}

// KeptRunLines is the folder under the state folder state where project's
// NOW lines wait that the forge would not take: `skein log now` writes
// them on its next call. A state folder not read ("") is refused.
func KeptRunLines(state, project string) (string, error) {
	if !safeName.MatchString(project) {
		return "", fmt.Errorf("%q is not a project skein.toml allows", project)
	}
	if state == "" {
		return "", ErrNoState
	}
	return filepath.Join(state, project, "runlog-kept"), nil
}
