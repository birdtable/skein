package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineMessages returns a spec.EngineMessages that calls m through r,
// one edge event per message handed over, its target the receiver, and l,
// the engine door's row, registered in Linked; it is an error only where
// Register refuses l. It holds no state of its own and changes no argument
// and no result (7.7 rule 10).
func WrapEngineMessages(m spec.EngineMessages, r *Recorder, l Link) (spec.EngineMessages, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineMessagesEdge{m: m, r: r, adapter: l.Adapter}, nil
}

type engineMessagesEdge struct {
	m       spec.EngineMessages
	r       *Recorder
	adapter string
}

// Send is spec.EngineMessages' Send, recorded.
func (w engineMessagesEdge) Send(ctx context.Context, msg spec.HostMessage) (spec.HostMessage, error) {
	out := msg
	err := w.r.CallContext(ctx, w.adapter, "message", msg.To, func() (Sent, error) {
		var err error
		out, err = w.m.Send(ctx, msg)
		return Sent{}, err
	})
	return out, err
}
