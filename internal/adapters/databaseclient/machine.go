package databaseclient

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DatabaseSizes is the message of its name.
func (c *Client) DatabaseSizes(ctx context.Context, machine string, since time.Time) ([]spec.DatabaseSize, error) {
	return one[[]spec.DatabaseSize](ctx, c, "DatabaseSizes", machine, since)
}

// DatabaseSchema is the message of its name, which a fleet's database
// answers too.
func (c *Client) DatabaseSchema(ctx context.Context) (spec.DatabaseSchema, error) {
	return one[spec.DatabaseSchema](ctx, c, "DatabaseSchema")
}

// JobRuns is the message of its name.
func (c *Client) JobRuns(ctx context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	return one[[]spec.JobRun](ctx, c, "JobRuns", ask)
}

// JobPeaks is the message of its name.
func (c *Client) JobPeaks(ctx context.Context, ask spec.JobPeaksAsk) ([]spec.JobPeak, error) {
	return one[[]spec.JobPeak](ctx, c, "JobPeaks", ask)
}

// LastProof is the message of its name.
func (c *Client) LastProof(ctx context.Context, ask spec.JobProofAsk) (spec.JobRun, bool, error) {
	return found[spec.JobRun](ctx, c, "LastProof", ask)
}

// MachineEventSums is the message of its name.
func (c *Client) MachineEventSums(ctx context.Context, kind string, from time.Time, to time.Time) ([]spec.EventSum, error) {
	return one[[]spec.EventSum](ctx, c, "MachineEventSums", kind, from, to)
}

// Projects is the message of its name.
func (c *Client) Projects(ctx context.Context) ([]spec.ProjectEntry, error) {
	return one[[]spec.ProjectEntry](ctx, c, "Projects")
}

// RoomHeld is the message of its name.
func (c *Client) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	return one[[]spec.RoomHolding](ctx, c, "RoomHeld", machine)
}

// RunsOfEngine is the message of its name.
func (c *Client) RunsOfEngine(ctx context.Context, machine string) ([]spec.EngineRun, error) {
	return one[[]spec.EngineRun](ctx, c, "RunsOfEngine", machine)
}

// KeepJobRun is the message of its name.
func (c *Client) KeepJobRun(ctx context.Context, r spec.JobRun, before time.Time) error {
	return c.write(ctx, "KeepJobRun", r, before)
}

// PutEngineRun is the message of its name.
func (c *Client) PutEngineRun(ctx context.Context, r spec.EngineRun) error {
	return c.write(ctx, "PutEngineRun", r)
}

// PutProject is the message of its name.
func (c *Client) PutProject(ctx context.Context, e spec.ProjectEntry) error {
	return c.write(ctx, "PutProject", e)
}

// UpkeepSettings is the message of its name.
func (c *Client) UpkeepSettings(ctx context.Context) ([]spec.UpkeepSettings, error) {
	return one[[]spec.UpkeepSettings](ctx, c, "UpkeepSettings")
}

// PutUpkeepSettings is the message of its name.
func (c *Client) PutUpkeepSettings(ctx context.Context, s spec.UpkeepSettings) error {
	return c.write(ctx, "PutUpkeepSettings", s)
}

// ShowSlots is the message of its name.
func (c *Client) ShowSlots(ctx context.Context, machine string, rows []spec.RoomHolding) error {
	return c.write(ctx, "ShowSlots", machine, rows)
}

// AccountWindows is the message of its name.
func (c *Client) AccountWindows(ctx context.Context, machine string) ([]spec.AccountWindow, error) {
	return one[[]spec.AccountWindow](ctx, c, "AccountWindows", machine)
}

// ShowAccountWindows is the message of its name.
func (c *Client) ShowAccountWindows(ctx context.Context, machine string, rows []spec.AccountWindow) error {
	return c.write(ctx, "ShowAccountWindows", machine, rows)
}

// ReleaseRoom is the message of its name.
func (c *Client) ReleaseRoom(ctx context.Context, machine string, resource string, holder string) error {
	return c.write(ctx, "ReleaseRoom", machine, resource, holder)
}

// Jobs is the database's jobs. It takes a context and may fail, which the
// store's own does not: a database not reached has no jobs to say.
func (c *Client) Jobs(ctx context.Context) ([]spec.JobState, error) {
	return one[[]spec.JobState](ctx, c, "Jobs")
}

// FleetList is the machine's list of fleets, read by name.
func (c *Client) FleetList(ctx context.Context) ([]spec.Fleet, error) {
	return one[[]spec.Fleet](ctx, c, "FleetList")
}
