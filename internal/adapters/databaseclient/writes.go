package databaseclient

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DropHostTimer is the message of its name.
func (c *Client) DropHostTimer(ctx context.Context, project string, machine string, agent string, kind string, ref string) error {
	return c.write(ctx, "DropHostTimer", project, machine, agent, kind, ref)
}

// DropStart is the message of its name.
func (c *Client) DropStart(ctx context.Context, project string, machine string, agent string) error {
	return c.write(ctx, "DropStart", project, machine, agent)
}

// PutBinding is the message of its name.
func (c *Client) PutBinding(ctx context.Context, b spec.Binding) error {
	return c.write(ctx, "PutBinding", b)
}

// PutConfig is the message of its name.
func (c *Client) PutConfig(ctx context.Context, row spec.ConfigRow) error {
	return c.write(ctx, "PutConfig", row)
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

// PutProbe is the message of its name.
func (c *Client) PutProbe(ctx context.Context, project string, st spec.ProbeState) error {
	return c.write(ctx, "PutProbe", project, st)
}

// PutTimer is the message of its name.
func (c *Client) PutTimer(ctx context.Context, t spec.Timer) error {
	return c.write(ctx, "PutTimer", t)
}

// PutWait is the message of its name.
func (c *Client) PutWait(ctx context.Context, project string, wait spec.Wait) error {
	return c.write(ctx, "PutWait", project, wait)
}

// RemoveWait is the message of its name.
func (c *Client) RemoveWait(ctx context.Context, project string, wait spec.Wait) error {
	return c.write(ctx, "RemoveWait", project, wait)
}
