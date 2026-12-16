package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineStream returns a spec.EngineStream that opens the stream through
// r, one edge event per Follow, timed to the engine's answer and not to the
// stream's life, and l, the engine door's row, registered in Linked; it is
// an error only where Register refuses l. It holds no state of its own and
// changes no argument and no result (7.7 rule 10).
func WrapEngineStream(stream spec.EngineStream, r *Recorder, l Link) (spec.EngineStream, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineStreamEdge{stream: stream, r: r, adapter: l.Adapter}, nil
}

type engineStreamEdge struct {
	stream  spec.EngineStream
	r       *Recorder
	adapter string
}

// Follow is spec.EngineStream's Follow, its opening recorded.
func (w engineStreamEdge) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	var out <-chan spec.Moved
	err := w.r.CallContext(ctx, w.adapter, "stream", "", func() (Sent, error) {
		var err error
		out, err = w.stream.Follow(ctx, after)
		return Sent{}, err
	})
	return out, err
}
