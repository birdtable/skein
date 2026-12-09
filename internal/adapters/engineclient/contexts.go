package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineContexts = Client{}

// Contexts is each of q's agents' context, which skein-engine reads from
// their transcripts.
func (c Client) Contexts(ctx context.Context, q spec.ContextsAsk) ([]spec.ContextReading, error) {
	q.Contract = spec.DoorVersion
	var got spec.EngineContextRows
	if err := c.post(ctx, spec.EngineContextsPath, q, &got, &got.Contract); err != nil {
		return nil, err
	}
	return got.Contexts, nil
}

// post sends ask to path and reads the answer into out, held to the door's
// number, which out's decoding puts at contract.
func (c Client) post(ctx context.Context, path string, ask, out any, contractOf *int) error {
	body, err := json.Marshal(ask)
	if err != nil {
		return err
	}
	if err := c.call(ctx, http.MethodPost, path, body, out); err != nil {
		return err
	}
	return contract(*contractOf)
}
