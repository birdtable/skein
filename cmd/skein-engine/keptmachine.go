package main

// What the Engine asks the machine's database again and again, held as a
// fleet's lists are (kept.go): the registry of projects, which every hook call
// looks one up in, the fleets the Engine owns, the machine's room, the
// databases' upkeep settings and the job runs (kepttimed.go).

import (
	"context"
	"maps"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// machineDatabase is the machine's database and what is held of it.
type machineDatabase struct {
	*database

	projects heldRows[spec.ProjectEntry]
	fleets   heldRows[spec.Fleet]
	room     heldRows[spec.RoomHolding]
	settings heldRows[spec.UpkeepSettings]
	runs     heldRows[runsRead]
}

// The machine's lists held. Its writes are the Engine's own, which alone drop
// them.
const (
	projectsHeld = "projects"
	fleetsHeld   = "engine_fleets"
	roomHeld     = "machine_room"
	settingsHeld = "upkeep_settings"
	runsHeld     = "job_runs"
)

func (m *machineDatabase) tables() heldTables {
	return heldTables{projectsHeld: &m.projects, fleetsHeld: &m.fleets, roomHeld: &m.room, settingsHeld: &m.settings, runsHeld: &m.runs}
}

// machineMovedBy is the machine's lists each write may move. A write it does
// not name may move any of them.
//
//nolint:gochecknoglobals // a table, read only
var machineMovedBy = map[string][]string{
	"CountSend": {}, "PutEngineRun": {}, "PutMachineEvents": {}, "ShowAccountWindows": {},
	"PutProject": {projectsHeld}, "ForgetProject": {projectsHeld},
	"HandFleet": {fleetsHeld}, "TakeFleet": {fleetsHeld},
	"HoldRoom": {roomHeld}, "ReleaseRoom": {roomHeld}, "ShowSlots": {roomHeld},
	"PutUpkeepSettings": {settingsHeld},
	"KeepJobRun":        {runsHeld},
}

// holdsProjects is db as the machine's database, its registry of projects held
// as the one under state (spec.HoldProjectRows).
func holdsProjects(state string, db *database) *machineDatabase {
	m := &machineDatabase{database: db}
	db.holds(m.tables(), machineMovedBy)
	spec.HoldProjectRows(state, m)
	return m
}

// Projects is the registry, by name, as held.
func (m *machineDatabase) Projects(ctx context.Context) ([]spec.ProjectEntry, error) {
	return cloned(m.projects.read(ctx, "", func() ([]spec.ProjectEntry, error) { return m.Client.Projects(ctx) }))
}

// RoomHeld is the client's, as held.
func (m *machineDatabase) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	return cloned(m.room.read(ctx, machine, func() ([]spec.RoomHolding, error) { return m.Client.RoomHeld(ctx, machine) }))
}

// UpkeepSettings is the client's, as held.
func (m *machineDatabase) UpkeepSettings(ctx context.Context) ([]spec.UpkeepSettings, error) {
	return cloned(m.settings.read(ctx, "", func() ([]spec.UpkeepSettings, error) { return m.Client.UpkeepSettings(ctx) }))
}

// FleetList is the list of the fleets the Engine owns.
func (m *machineDatabase) FleetList() spec.FleetList { return fleetList{m} }

type fleetList struct{ m *machineDatabase }

// Read is the list as held, each fleet's environment its reader's own.
func (l fleetList) Read(ctx context.Context) ([]spec.Fleet, error) {
	all, err := cloned(l.m.fleets.read(ctx, "", func() ([]spec.Fleet, error) { return l.m.Client.FleetList(ctx) }))
	for i := range all {
		all[i].Env = maps.Clone(all[i].Env)
	}
	return all, err
}

func (l fleetList) Hand(ctx context.Context, f spec.Fleet) (bool, error) {
	return l.m.HandFleet(ctx, f)
}

func (l fleetList) Take(ctx context.Context, name string) (bool, error) {
	return l.m.TakeFleet(ctx, name)
}
