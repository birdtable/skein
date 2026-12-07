package engineclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxAnchors is the most bytes a list of anchors may hold: a row is a few
// hundred, and a fleet anchored hourly writes under 9000 a year.
const maxAnchors = 64 << 20

var _ spec.EngineAnchors = Client{}

// AnchorState asks for machine's chain head and newest anchors row in the
// fleet project.
func (c Client) AnchorState(ctx context.Context, project, machine string) (spec.AnchorState, error) {
	var m spec.EngineAnchorState
	if err := c.anchorGet(ctx, spec.EngineAnchorStatePath, project, machine, &m); err != nil {
		return spec.AnchorState{}, err
	}
	out := spec.AnchorState{Head: spec.Head{Seq: m.Seq, Hash: m.Hash}}
	if m.Last != nil {
		last := m.Last.Row()
		out.Last = &last
	}
	return out, contract(m.Contract)
}

// Anchors asks for machine's anchors and gaps in the fleet project, oldest
// first.
func (c Client) Anchors(ctx context.Context, project, machine string) ([]spec.AnchorRow, error) {
	var m spec.EngineAnchorList
	if err := c.anchorGet(ctx, spec.EngineAnchorsPath, project, machine, &m); err != nil {
		return nil, err
	}
	var out []spec.AnchorRow
	for _, row := range m.Anchors {
		out = append(out, row.Row())
	}
	return out, contract(m.Contract)
}

// PutAnchor sends one anchors row to the fleet project, and returns once the
// engine has committed it.
func (c Client) PutAnchor(ctx context.Context, project string, row spec.AnchorRow) error {
	return c.write(ctx, spec.EngineAnchorPath, spec.EngineAnchor{Contract: spec.ContractVersion, Project: project, Anchor: spec.AnchorMessage(row)})
}

// anchorGet reads path's answer for machine of the fleet project into out.
// It reads a fleet's database, so it has the ledger read's time.
func (c Client) anchorGet(ctx context.Context, path, project, machine string, out any) error {
	q := url.Values{spec.EngineFleetQuery: {project}, "machine": {machine}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine"+path+"?"+q.Encode(), http.NoBody)
	if err != nil {
		return err
	}
	hc, addr, err := c.client(LedgerTimeout)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return dialErr(addr, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the answer is read; a close that fails loses nothing
	if resp.StatusCode != http.StatusOK {
		return refusal(resp, http.MethodGet, path)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnchors)).Decode(out); err != nil {
		return fmt.Errorf("skein-engine's answer to %s is not its message: %w", path, err)
	}
	return nil
}
