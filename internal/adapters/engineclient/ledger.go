package engineclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LedgerTimeout is the longest the ledger's read may take: unlike the other
// calls it reads a fleet's database, and sends every line of its chain.
const LedgerTimeout = 2 * time.Minute

// Ledger writes to w the chain of machine in the fleet project, every
// machine's where machine is "", as the engine reads it from the fleet's
// database (spec.EngineLedger). An answer whose trailer does not say it
// ended whole is cut short, an error, whatever w was given.
func (c Client) Ledger(ctx context.Context, project, machine string, w io.Writer) error {
	return c.LedgerAfter(ctx, project, machine, 0, w)
}

// LedgerAfter is Ledger from past seq after of machine's chain.
func (c Client) LedgerAfter(ctx context.Context, project, machine string, after uint64, w io.Writer) error {
	q := url.Values{}
	if machine != "" {
		q.Set(spec.EngineMachineQuery, machine)
	}
	if after > 0 {
		q.Set(spec.EngineAfterQuery, strconv.FormatUint(after, 10))
	}
	return c.ledger(ctx, project, q, w)
}

// LedgerPicked is Ledger of the lines pick names (spec.EnginePicker).
func (c Client) LedgerPicked(ctx context.Context, project, machine string, pick spec.LedgerPick, w io.Writer) error {
	q := url.Values{spec.EngineActionQuery: pick.Actions}
	if machine != "" {
		q.Set(spec.EngineMachineQuery, machine)
	}
	if !pick.Since.IsZero() {
		q.Set(spec.EngineSinceQuery, pick.Since.UTC().Format(time.RFC3339Nano))
	}
	return c.ledger(ctx, project, q, w)
}

// ledger is one GET of project's ledger under the query q, written to w.
func (c Client) ledger(ctx context.Context, project string, q url.Values, w io.Writer) error {
	q.Set(spec.EngineFleetQuery, project)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine"+spec.EngineLedgerPath+"?"+q.Encode(), http.NoBody)
	if err != nil {
		return err
	}
	hc, addr, err := c.client(LedgerTimeout)
	if err != nil {
		return err
	}
	defer runcost.Trace("engine " + http.MethodGet + " " + spec.EngineLedgerPath)()
	resp, err := hc.Do(req)
	if err != nil {
		return dialErr(addr, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the answer is read; a close that fails loses nothing
	if resp.StatusCode != http.StatusOK {
		return refusal(resp, http.MethodGet, spec.EngineLedgerPath)
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		return fmt.Errorf("read %s's history from skein-engine: %w", project, err)
	}
	if resp.Trailer.Get(spec.EngineLedgerEnd) != spec.EngineLedgerWhole {
		return fmt.Errorf("skein-engine's answer of %s's history ended before its chain did", project)
	}
	return nil
}

// RecordLine sends line, an unsealed line of the fleet project's ledger, and
// returns once the engine has committed it (spec.LedgerRecorder).
func (c Client) RecordLine(ctx context.Context, project string, line []byte) error {
	return c.write(ctx, spec.EngineLedgerPath, spec.EngineLedgerLine{Contract: spec.DoorVersion, Project: project, Line: line})
}
