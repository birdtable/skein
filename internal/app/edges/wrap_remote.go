package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// RemoteAdapter is the adapter name of every remote edge:
// skein.edge.remote.launch, .state and .events.
const RemoteAdapter = "remote"

// WrapRemote is d with every method going through rec: one edge event per
// call, a failed one with its reason code, and Door's results returned as
// they came. It links remote, so skein doctor --edges lists it though
// nothing is called. target is the far side's address, redacted by the
// Recorder to a host. The wrapper holds no state of its own.
func WrapRemote(d spec.Door, rec *Recorder, target string) (spec.Door, error) {
	err := Register(Link{Adapter: RemoteAdapter, Direction: "out, network",
		Protocol: "HTTPS, outbound only",
		R9:       "open: unreachable degrades to local caps"})
	if err != nil {
		return nil, err
	}
	return door{d: d, rec: rec, target: target}, nil
}

type door struct {
	d      spec.Door
	rec    *Recorder
	target string
}

// Launch is the far side's, recorded as skein.edge.remote.launch.
func (w door) Launch(ctx context.Context, cmd spec.Command) (string, error) {
	var h string
	err := w.rec.Call(RemoteAdapter, "launch", w.target, func() (Sent, error) {
		var err error
		h, err = w.d.Launch(ctx, cmd)
		return Sent{}, err
	})
	return h, err
}

// State is the far side's, recorded as skein.edge.remote.state.
func (w door) State(ctx context.Context, handle string) (spec.Observation, error) {
	var o spec.Observation
	err := w.rec.Call(RemoteAdapter, "state", w.target, func() (Sent, error) {
		var err error
		o, err = w.d.State(ctx, handle)
		return Sent{}, err
	})
	return o, err
}

// Events is the far side's, recorded as skein.edge.remote.events.
func (w door) Events(ctx context.Context, handle, cursor string) ([]spec.Event, string, error) {
	var (
		evs  []spec.Event
		next string
	)
	err := w.rec.Call(RemoteAdapter, "events", w.target, func() (Sent, error) {
		var err error
		evs, next, err = w.d.Events(ctx, handle, cursor)
		return Sent{}, err
	})
	return evs, next, err
}
