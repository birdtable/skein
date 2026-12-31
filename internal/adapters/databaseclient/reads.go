package databaseclient

import (
	"context"
	"io"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// AgentStates is the message of its name.
func (c *Client) AgentStates(ctx context.Context, project string) ([]spec.AgentState, error) {
	return one[[]spec.AgentState](ctx, c, "AgentStates", project)
}

// AgentsShown is the message of its name.
func (c *Client) AgentsShown(ctx context.Context, project string) ([]spec.AgentShown, error) {
	return one[[]spec.AgentShown](ctx, c, "AgentsShown", project)
}

// AnchorState is the message of its name.
func (c *Client) AnchorState(ctx context.Context, machine string) (spec.AnchorState, error) {
	return one[spec.AnchorState](ctx, c, "AnchorState", machine)
}

// Anchors is the message of its name.
func (c *Client) Anchors(ctx context.Context, machine string) ([]spec.AnchorRow, error) {
	return one[[]spec.AnchorRow](ctx, c, "Anchors", machine)
}

// AppLooked is the message of its name.
func (c *Client) AppLooked(ctx context.Context, project string) (time.Time, error) {
	return one[time.Time](ctx, c, "AppLooked", project)
}

// Binding is the message of its name.
func (c *Client) Binding(ctx context.Context, project string, agent string) (spec.Binding, error) {
	return one[spec.Binding](ctx, c, "Binding", project, agent)
}

// Bindings is the message of its name.
func (c *Client) Bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	return one[[]spec.Binding](ctx, c, "Bindings", project)
}

// Config is the message of its name.
func (c *Client) Config(ctx context.Context, project string, agent string, kind string, key string) (spec.ConfigRow, error) {
	return one[spec.ConfigRow](ctx, c, "Config", project, agent, kind, key)
}

// EventPage is the message of its name.
func (c *Client) EventPage(ctx context.Context, project string, kind string, from time.Time, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
	return found[[]spec.SpoolEvent](ctx, c, "EventPage", project, kind, from, to, after)
}

// EventsHeld is the message of its name.
func (c *Client) EventsHeld(ctx context.Context, project string, kind string, from time.Time, to time.Time, after spec.EventCursor) (int, error) {
	return one[int](ctx, c, "EventsHeld", project, kind, from, to, after)
}

// EventsOfKind is the message of its name.
func (c *Client) EventsOfKind(ctx context.Context, project string, kind string, from time.Time, to time.Time) ([]spec.SpoolEvent, error) {
	return one[[]spec.SpoolEvent](ctx, c, "EventsOfKind", project, kind, from, to)
}

// FactsHeld is the message of its name.
func (c *Client) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	return found[transcriptfact.Held](ctx, c, "FactsHeld", project, id, read)
}

// FleetHeldNotes is the message of its name.
func (c *Client) FleetHeldNotes(ctx context.Context, project string, machine string) ([]spec.HeldNote, error) {
	return one[[]spec.HeldNote](ctx, c, "FleetHeldNotes", project, machine)
}

// Head is the message of its name.
func (c *Client) Head(ctx context.Context, machine string) (spec.Head, error) {
	return one[spec.Head](ctx, c, "Head", machine)
}

// HeldNotes is the message of its name.
func (c *Client) HeldNotes(ctx context.Context, project string, machine string, agent string) ([]spec.HeldNote, error) {
	return one[[]spec.HeldNote](ctx, c, "HeldNotes", project, machine, agent)
}

// HeldStarts is the message of its name.
func (c *Client) HeldStarts(ctx context.Context, project string, machine string) ([]spec.HostQueued, error) {
	return one[[]spec.HostQueued](ctx, c, "HeldStarts", project, machine)
}

// Holds is the message of its name.
func (c *Client) Holds(ctx context.Context, project string) ([]spec.StopHold, error) {
	return one[[]spec.StopHold](ctx, c, "Holds", project)
}

// HostTimers is the message of its name.
func (c *Client) HostTimers(ctx context.Context, project string, machine string) ([]spec.HostTimer, error) {
	return one[[]spec.HostTimer](ctx, c, "HostTimers", project, machine)
}

// Instance is the message of its name.
func (c *Client) Instance(ctx context.Context, project string, name string) (spec.Instance, bool, error) {
	return found[spec.Instance](ctx, c, "Instance", project, name)
}

// Instances is the message of its name.
func (c *Client) Instances(ctx context.Context, project string) ([]spec.Instance, error) {
	return one[[]spec.Instance](ctx, c, "Instances", project)
}

// LastGiven is the message of its name.
func (c *Client) LastGiven(ctx context.Context, project string) (spec.Given, error) {
	return one[spec.Given](ctx, c, "LastGiven", project)
}

// LastHooks is the message of its name.
func (c *Client) LastHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error) {
	return one[[]spec.LastHook](ctx, c, "LastHooks", q)
}

// Launch is the message of its name.
func (c *Client) Launch(ctx context.Context, project string, agent string) (spec.Launch, bool, error) {
	return found[spec.Launch](ctx, c, "Launch", project, agent)
}

// Launches is the message of its name.
func (c *Client) Launches(ctx context.Context, project string) ([]spec.Launch, error) {
	return one[[]spec.Launch](ctx, c, "Launches", project)
}

// LedgerAfter is the message of its name.
func (c *Client) LedgerAfter(ctx context.Context, machine string, after uint64, out io.Writer) error {
	b, err := one[[]byte](ctx, c, "LedgerAfter", machine, after)
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	return err
}

// LedgerLines is the message of its name.
func (c *Client) LedgerLines(ctx context.Context, machine string, out io.Writer) error {
	b, err := one[[]byte](ctx, c, "LedgerLines", machine)
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	return err
}

// LedgerPicked is the message of its name.
func (c *Client) LedgerPicked(ctx context.Context, machine string, pick spec.LedgerPick, out io.Writer) error {
	b, err := one[[]byte](ctx, c, "LedgerPicked", machine, pick)
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	return err
}

// NoteNeeded is the message of its name.
func (c *Client) NoteNeeded(ctx context.Context, path string, since time.Time) (bool, error) {
	return one[bool](ctx, c, "NoteNeeded", path, since)
}

// OpenNotices is the message of its name.
func (c *Client) OpenNotices(ctx context.Context, project string) ([]spec.Notice, error) {
	return one[[]spec.Notice](ctx, c, "OpenNotices", project)
}

// Probes is the message of its name.
func (c *Client) Probes(ctx context.Context, project string) ([]spec.ProbeState, error) {
	return one[[]spec.ProbeState](ctx, c, "Probes", project)
}

// Query is the message of its name.
func (c *Client) Query(ctx context.Context, view string, filter map[string]string, page spec.Page) (spec.Rows, error) {
	return one[spec.Rows](ctx, c, "Query", view, filter, page)
}

// Queued is the message of its name.
func (c *Client) Queued(ctx context.Context, project string) ([]spec.Queued, error) {
	return one[[]spec.Queued](ctx, c, "Queued", project)
}

// Report is the message of its name.
func (c *Client) Report(ctx context.Context, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	return one[[]spec.ReportAgent](ctx, c, "Report", q)
}

// StartedConfig is the message of its name.
func (c *Client) StartedConfig(ctx context.Context, project string, agent string) (spec.ConfigRow, error) {
	return one[spec.ConfigRow](ctx, c, "StartedConfig", project, agent)
}

// StartedConfigs is the message of its name.
func (c *Client) StartedConfigs(ctx context.Context, project string) ([]spec.ConfigRow, error) {
	return one[[]spec.ConfigRow](ctx, c, "StartedConfigs", project)
}

// Usage is the message of its name.
func (c *Client) Usage(ctx context.Context, q spec.UsageAsk) (spec.FleetUsage, error) {
	return one[spec.FleetUsage](ctx, c, "Usage", q)
}

// Waits is the message of its name.
func (c *Client) Waits(ctx context.Context, project string) ([]spec.Wait, error) {
	return one[[]spec.Wait](ctx, c, "Waits", project)
}
