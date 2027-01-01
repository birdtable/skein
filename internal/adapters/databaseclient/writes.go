package databaseclient

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// AddNotice is the message of its name.
func (c *Client) AddNotice(ctx context.Context, n spec.Notice) error {
	return c.write(ctx, "AddNotice", n)
}

// BindSession is the message of its name: a *spec.BindingInTheWay comes back
// as the one the database refused with.
func (c *Client) BindSession(ctx context.Context, s spec.SessionBind) error {
	return c.write(ctx, "BindSession", s)
}

// CountSend is the message of its name.
func (c *Client) CountSend(ctx context.Context, s spec.SendCount) (int, error) {
	return one[int](ctx, c, "CountSend", s)
}

// DenyDecision is the message of its name.
func (c *Client) DenyDecision(ctx context.Context, d spec.Decision) error {
	return c.write(ctx, "DenyDecision", d)
}

// DoneQueued is the message of its name.
func (c *Client) DoneQueued(ctx context.Context, project, agent string) error {
	return c.write(ctx, "DoneQueued", project, agent)
}

// DropHostTimer is the message of its name.
func (c *Client) DropHostTimer(ctx context.Context, project string, machine string, agent string, kind string, ref string) error {
	return c.write(ctx, "DropHostTimer", project, machine, agent, kind, ref)
}

// DropNotes is the message of its name.
func (c *Client) DropNotes(ctx context.Context, project, machine, agent string, l spec.LetGo) error {
	return c.write(ctx, "DropNotes", project, machine, agent, l)
}

// DropShown is the message of its name.
func (c *Client) DropShown(ctx context.Context, project string, agents []string) error {
	return c.write(ctx, "DropShown", project, agents)
}

// DropStart is the message of its name.
func (c *Client) DropStart(ctx context.Context, project string, machine string, agent string) error {
	return c.write(ctx, "DropStart", project, machine, agent)
}

// EndSession is the message of its name.
func (c *Client) EndSession(ctx context.Context, project, agent, session string, at time.Time) error {
	return c.write(ctx, "EndSession", project, agent, session, at)
}

// ForgetProject is the message of its name.
func (c *Client) ForgetProject(ctx context.Context, name string) (bool, error) {
	return one[bool](ctx, c, "ForgetProject", name)
}

// HandNotes is the message of its name.
func (c *Client) HandNotes(ctx context.Context, project, machine, agent string, ids []string, at time.Time) error {
	return c.write(ctx, "HandNotes", project, machine, agent, ids, at)
}

// HoldMessage is the message of its name.
func (c *Client) HoldMessage(ctx context.Context, m spec.HostMessage, machine string) error {
	return c.write(ctx, "HoldMessage", m, machine)
}

// HoldNote is the message of its name.
func (c *Client) HoldNote(ctx context.Context, n spec.HeldNote) error {
	return c.write(ctx, "HoldNote", n)
}

// HoldQueued is the message of its name.
func (c *Client) HoldQueued(ctx context.Context, project, agent, machine string) error {
	return c.write(ctx, "HoldQueued", project, agent, machine)
}

// HandFleet is the message of its name.
func (c *Client) HandFleet(ctx context.Context, f spec.Fleet) (bool, error) {
	return one[bool](ctx, c, "HandFleet", f)
}

// HoldRoom is the message of its name.
func (c *Client) HoldRoom(ctx context.Context, h spec.RoomHolding) error {
	return c.write(ctx, "HoldRoom", h)
}

// HoldStart is the message of its name.
func (c *Client) HoldStart(ctx context.Context, q spec.HostQueued) error {
	return c.write(ctx, "HoldStart", q)
}

// MoveBinding is the message of its name.
func (c *Client) MoveBinding(ctx context.Context, project, from, to string) error {
	return c.write(ctx, "MoveBinding", project, from, to)
}

// MoveConfigs is the message of its name.
func (c *Client) MoveConfigs(ctx context.Context, project, from, to string) error {
	return c.write(ctx, "MoveConfigs", project, from, to)
}

// PutAgentRound is the message of its name.
func (c *Client) PutAgentRound(ctx context.Context, r spec.AgentRound) error {
	return c.write(ctx, "PutAgentRound", r)
}

// PutAgentState is the message of its name.
func (c *Client) PutAgentState(ctx context.Context, a spec.AgentState) error {
	return c.write(ctx, "PutAgentState", a)
}

// PutAnchor is the message of its name.
func (c *Client) PutAnchor(ctx context.Context, row spec.AnchorRow) error {
	return c.write(ctx, "PutAnchor", row)
}

// PutAppLook is the message of its name.
func (c *Client) PutAppLook(ctx context.Context, project string, at time.Time) error {
	return c.write(ctx, "PutAppLook", project, at)
}

// PutBinding is the message of its name.
func (c *Client) PutBinding(ctx context.Context, b spec.Binding) error {
	return c.write(ctx, "PutBinding", b)
}

// PutConfig is the message of its name.
func (c *Client) PutConfig(ctx context.Context, row spec.ConfigRow) error {
	return c.write(ctx, "PutConfig", row)
}

// PutDecision is the message of its name.
func (c *Client) PutDecision(ctx context.Context, d spec.Decision) error {
	return c.write(ctx, "PutDecision", d)
}

// PutEvent is the message of its name.
func (c *Client) PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	return c.write(ctx, "PutEvent", e, payload)
}

// PutEventLater is the message of its name.
func (c *Client) PutEventLater(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	return c.write(ctx, "PutEventLater", e, payload)
}

// PutEvents is the message of its name.
func (c *Client) PutEvents(ctx context.Context, puts []spec.EventPut) error {
	return c.write(ctx, "PutEvents", puts)
}

// PutEventsLater is the message of its name.
func (c *Client) PutEventsLater(ctx context.Context, puts []spec.EventPut) error {
	return c.write(ctx, "PutEventsLater", puts)
}

// PutFacts is the message of its name.
func (c *Client) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	return one[spec.FactRound](ctx, c, "PutFacts", project, notes, sweeps)
}

// PutGiven is the message of its name.
func (c *Client) PutGiven(ctx context.Context, project, machine string, g spec.Given) error {
	return c.write(ctx, "PutGiven", project, machine, g)
}

// PutHolds is the message of its name.
func (c *Client) PutHolds(ctx context.Context, holds []spec.StopHold, overStops bool) error {
	return c.write(ctx, "PutHolds", holds, overStops)
}

// PutHostTimer is the message of its name.
func (c *Client) PutHostTimer(ctx context.Context, t spec.HostTimer) error {
	return c.write(ctx, "PutHostTimer", t)
}

// PutInstance is the message of its name.
func (c *Client) PutInstance(ctx context.Context, in spec.Instance) error {
	return c.write(ctx, "PutInstance", in)
}

// PutLaunch is the message of its name.
func (c *Client) PutLaunch(ctx context.Context, l spec.Launch) error {
	return c.write(ctx, "PutLaunch", l)
}

// PutMachineEvents is the message of its name.
func (c *Client) PutMachineEvents(ctx context.Context, events []spec.SpoolEvent) error {
	return c.write(ctx, "PutMachineEvents", events)
}

// PutMessage is the message of its name.
func (c *Client) PutMessage(ctx context.Context, m spec.HostMessage) error {
	return c.write(ctx, "PutMessage", m)
}

// PutNotice is the message of its name.
func (c *Client) PutNotice(ctx context.Context, n spec.Notice) error {
	return c.write(ctx, "PutNotice", n)
}

// PutOrchestrator is the message of its name.
func (c *Client) PutOrchestrator(ctx context.Context, o spec.Orchestrator) error {
	return c.write(ctx, "PutOrchestrator", o)
}

// PutProbe is the message of its name.
func (c *Client) PutProbe(ctx context.Context, project string, st spec.ProbeState) error {
	return c.write(ctx, "PutProbe", project, st)
}

// PutQueued is the message of its name.
func (c *Client) PutQueued(ctx context.Context, q spec.Queued) error {
	return c.write(ctx, "PutQueued", q)
}

// PutTimer is the message of its name.
func (c *Client) PutTimer(ctx context.Context, t spec.Timer) error {
	return c.write(ctx, "PutTimer", t)
}

// PutWait is the message of its name.
func (c *Client) PutWait(ctx context.Context, project string, wait spec.Wait) error {
	return c.write(ctx, "PutWait", project, wait)
}

// RecordLine is SealLine for a caller with no use for the line's answer.
func (c *Client) RecordLine(ctx context.Context, project string, line []byte) error {
	_, err := c.SealLine(ctx, project, line)
	return err
}

// SealLine is the message of its name.
func (c *Client) SealLine(ctx context.Context, project string, line []byte) ([]byte, error) {
	return one[[]byte](ctx, c, "SealLine", project, line)
}

// ReleaseHolds is the message of its name.
func (c *Client) ReleaseHolds(ctx context.Context, project string, agents []string, scope string) ([]string, error) {
	return one[[]string](ctx, c, "ReleaseHolds", project, agents, scope)
}

// RemoveWait is the message of its name.
func (c *Client) RemoveWait(ctx context.Context, project string, wait spec.Wait) error {
	return c.write(ctx, "RemoveWait", project, wait)
}

// SeeAgent is the message of its name.
func (c *Client) SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error {
	return c.write(ctx, "SeeAgent", project, machine, agent, at)
}

// ShowAgents is the message of its name.
func (c *Client) ShowAgents(ctx context.Context, project string, shown []spec.AgentShown) error {
	return c.write(ctx, "ShowAgents", project, shown)
}

// TakeFleet is the message of its name.
func (c *Client) TakeFleet(ctx context.Context, name string) (bool, error) {
	return one[bool](ctx, c, "TakeFleet", name)
}
