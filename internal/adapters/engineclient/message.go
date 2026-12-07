package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineMessages = Client{}

// Send hands m, a message for an agent of the fleet m.Project, to the
// engine, whose Host delivers it on the engine's machine: m as the engine
// took it, Delivered and Session set where it went into a running
// session, Held where it waits.
func (c Client) Send(ctx context.Context, m spec.HostMessage) (spec.HostMessage, error) {
	body, err := json.Marshal(spec.EngineMessage{Contract: spec.ContractVersion, Project: m.Project, ID: m.ID, From: m.From, To: m.To,
		Text: m.Text, Thread: m.Thread, Ticket: m.Ticket, At: m.At})
	if err != nil {
		return m, err
	}
	var got spec.EngineDelivered
	if err := c.call(ctx, http.MethodPost, spec.EngineMessagePath, body, &got); err != nil {
		return m, err
	}
	if err := contract(got.Contract); err != nil {
		return m, err
	}
	m.Delivered, m.Session, m.Held = got.Delivered, got.Session, got.Held
	return m, nil
}
