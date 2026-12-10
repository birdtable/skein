package engineclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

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
	q := url.Values{spec.EngineFleetQuery: {project}}
	if machine != "" {
		q.Set(spec.EngineMachineQuery, machine)
	}
	if after > 0 {
		q.Set(spec.EngineAfterQuery, strconv.FormatUint(after, 10))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine"+spec.EngineLedgerPath+"?"+q.Encode(), http.NoBody)
	if err != nil {
		return err
	}
	hc, addr, err := c.client(LedgerTimeout)
	if err != nil {
		return err
	}
	key := ledgerKey(who(), addr, q.Encode())
	if raw, ok := recall(key, time.Now()); key != "" && ok {
		_, err := w.Write(raw)
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return dialErr(addr, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the answer is read; a close that fails loses nothing
	if resp.StatusCode != http.StatusOK {
		return refusal(resp, http.MethodGet, spec.EngineLedgerPath)
	}
	kept := &limited{max: memoLedger}
	into := w
	if key != "" {
		into = io.MultiWriter(w, kept)
	}
	if _, err := io.Copy(into, resp.Body); err != nil {
		return fmt.Errorf("read %s's ledger from skein-engine: %w", project, err)
	}
	if resp.Trailer.Get(spec.EngineLedgerEnd) != spec.EngineLedgerWhole {
		return fmt.Errorf("skein-engine's answer of %s's ledger ended before its chain did", project)
	}
	if key != "" && !kept.over {
		remember(key, kept.buf.Bytes(), time.Now())
	}
	return nil
}

// RecordLine sends line, an unsealed line of the fleet project's ledger, and
// returns once the engine has committed it (spec.LedgerRecorder).
func (c Client) RecordLine(ctx context.Context, project string, line []byte) error {
	return c.write(ctx, spec.EngineLedgerPath, spec.EngineLedgerLine{Contract: spec.DoorVersion, Project: project, Line: line})
}

// limited keeps what it is given up to max bytes; past them it keeps nothing
// and says so, so a chain longer than a worker keeps is never held whole.
type limited struct {
	buf  bytes.Buffer
	max  int
	over bool
}

// Write keeps p while the whole fits, and never fails.
func (l *limited) Write(p []byte) (int, error) {
	if !l.over && l.buf.Len()+len(p) > l.max {
		l.over = true
		l.buf.Reset()
	}
	if !l.over {
		l.buf.Write(p)
	}
	return len(p), nil
}
