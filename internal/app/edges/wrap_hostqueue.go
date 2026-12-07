package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineHostQueue returns a spec.EngineHostQueue that calls queue
// through r, one edge event per call, its target the fleet.
func WrapEngineHostQueue(queue spec.EngineHostQueue, r *Recorder, l Link) (spec.EngineHostQueue, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return hostQueueEdge{queue: queue, r: r, adapter: l.Adapter}, nil
}

type hostQueueEdge struct {
	queue   spec.EngineHostQueue
	r       *Recorder
	adapter string
}

func (w hostQueueEdge) call(ctx context.Context, op, project string, do func() error) error {
	return w.r.CallContext(ctx, w.adapter, op, project, func() (Sent, error) { return Sent{}, do() })
}

// HoldStart is spec.HostQueue's HoldStart, recorded.
func (w hostQueueEdge) HoldStart(ctx context.Context, q spec.HostQueued) error {
	return w.call(ctx, "host-hold", q.Project, func() error { return w.queue.HoldStart(ctx, q) })
}

// HeldStarts is spec.HostQueue's HeldStarts, recorded.
func (w hostQueueEdge) HeldStarts(ctx context.Context, project, machine string) (rows []spec.HostQueued, err error) {
	err = w.call(ctx, "host-held", project, func() error {
		rows, err = w.queue.HeldStarts(ctx, project, machine)
		return err
	})
	return rows, err
}

// DropStart is spec.HostQueue's DropStart, recorded.
func (w hostQueueEdge) DropStart(ctx context.Context, project, machine, agent string) error {
	return w.call(ctx, "host-drop", project, func() error { return w.queue.DropStart(ctx, project, machine, agent) })
}

// HoldQueued is spec.HeldQueue's HoldQueued, recorded.
func (w hostQueueEdge) HoldQueued(ctx context.Context, project, agent, machine string) error {
	return w.call(ctx, "queue-held", project, func() error { return w.queue.HoldQueued(ctx, project, agent, machine) })
}

// DoneQueued is spec.HeldQueue's DoneQueued, recorded.
func (w hostQueueEdge) DoneQueued(ctx context.Context, project, agent string) error {
	return w.call(ctx, "queue-done", project, func() error { return w.queue.DoneQueued(ctx, project, agent) })
}
