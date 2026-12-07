package door

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Deliverer delivers a message to an agent of a fleet the engine owns,
// on the engine's machine (HOST-8): the message as it was taken, delivered
// or held. A fleet not owned is ErrNotOwned.
type Deliverer interface {
	Deliver(ctx context.Context, project string, m spec.HostMessage) (spec.HostMessage, error)
}

// messageRoute adds the message's delivery to mux, where k delivers: held
// to the contract and read as every call is. A message with no id or no
// receiver is refused (400), one for another machine's agent where this
// one keeps no outbox is a conflict (409), and a fleet not owned 404.
func messageRoute(mux *http.ServeMux, k Keeper) {
	d, ok := k.(Deliverer)
	if !ok {
		return
	}
	mux.HandleFunc("POST "+spec.EngineMessagePath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineMessage
		if !read(w, r, &m, &m.Contract) {
			return
		}
		if m.ID == "" || m.To == "" {
			refuse(w, http.StatusBadRequest, fmt.Errorf("a message names its id and its receiver: got %q to %q", m.ID, m.To))
			return
		}
		got, err := d.Deliver(r.Context(), m.Project, spec.HostMessage{ID: m.ID, Project: m.Project, From: m.From, To: m.To,
			Text: m.Text, Thread: m.Thread, Ticket: m.Ticket, At: m.At})
		switch {
		case errors.Is(err, spec.ErrNoOutbox):
			refuse(w, http.StatusConflict, err)
		case err != nil:
			refused(w, err)
		default:
			answer(w, http.StatusOK, spec.EngineDelivered{Contract: spec.ContractVersion, Delivered: got.Delivered, Session: got.Session, Held: got.Held})
		}
	})
}
