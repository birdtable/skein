package door

// A fleet's ledger, written and read. POST LedgerPath is one line to
// record (spec.EngineLedgerLine), sealed and committed by the fleet's one
// writer before it is answered, as every write of its rows is. The ledger
// needs no owned fleet: either call opens the fleet's database by name, and
// a read of a fleet that has none answers no line, whole, making none. GET LedgerPath?fleet=<project>[&machine=<name>[&after=<seq>]]
// answers the chain of the machine, or of every machine where none is
// named, in the fleet's database, a line a row as the ledger file holds its
// lines (Rows' LedgerAfter); after is a place on one machine's chain, so it
// needs the machine, and only the links past it are sent. It reads only: the chain's check is the
// caller's, over what it is sent. The lines are sent as they are read, and
// the trailer spec.EngineLedgerEnd is set to spec.EngineLedgerWhole once
// the last is, so an answer cut short by a fault after its first line is
// told from a whole one. A fault before any line is refused as every call's.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// LedgerPath is the ledger's write and read.
const LedgerPath = spec.EngineLedgerPath

// ledgerRoutes adds the ledger's write and read to mux, the fleets' ledgers
// k's.
func ledgerRoutes(mux *http.ServeMux, k Keeper) {
	into := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, true) }
	writeInto(mux, into, LedgerPath, maxBody, func(m *spec.EngineLedgerLine) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineLedgerLine) error {
			return r.RecordLine(ctx, m.Project, m.Line)
		})
	mux.HandleFunc("GET "+LedgerPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		rows, err := k.Ledger(r.Context(), q.Get(spec.EngineFleetQuery), false)
		if err != nil {
			refused(w, err)
			return
		}
		after, err := afterOf(q)
		if err != nil {
			refused(w, err)
			return
		}
		pick, err := pickOf(q)
		if err != nil {
			refused(w, err)
			return
		}
		w.Header().Set("Trailer", spec.EngineLedgerEnd)
		w.Header().Set("Content-Type", "application/x-ndjson")
		sent := &counted{w: w}
		if rows != nil { // nil is a fleet with no database: no line, whole
			if err := sendLedger(r.Context(), rows, q.Get(spec.EngineMachineQuery), after, pick, sent); err != nil {
				if sent.n == 0 {
					w.Header().Del("Trailer")
					refused(w, err)
				}
				return
			}
		}
		w.Header().Set(spec.EngineLedgerEnd, spec.EngineLedgerWhole)
	})
}

// afterOf is the query's after, 0 where it names none; one that is no
// number, or names no machine, whose chain it is a place on, is ErrInvalid.
func afterOf(q url.Values) (uint64, error) {
	v := q.Get(spec.EngineAfterQuery)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil || q.Get(spec.EngineMachineQuery) == "" {
		return 0, fmt.Errorf("%w: after is a seq of one machine's chain, so it is a number and the request names the machine", ErrInvalid)
	}
	return n, nil
}

// pickedRows are rows that read the lines of a pick alone; others send the
// whole chain, which its reader picks from.
type pickedRows interface {
	LedgerPicked(ctx context.Context, machine string, pick spec.LedgerPick, w io.Writer) error
}

// sendLedger writes rows' lines to w: those of pick where it asks for some
// and the rows can read them alone, else the chain past after.
func sendLedger(ctx context.Context, rows Rows, machine string, after uint64, pick spec.LedgerPick, w io.Writer) error {
	if p, ok := rows.(pickedRows); ok && (!pick.Since.IsZero() || len(pick.Actions) > 0) {
		return p.LedgerPicked(ctx, machine, pick, w)
	}
	return rows.LedgerAfter(ctx, machine, after, w)
}

// pickOf is the query's since and action; a since that is no time is
// ErrInvalid.
func pickOf(q url.Values) (spec.LedgerPick, error) {
	pick := spec.LedgerPick{Actions: q[spec.EngineActionQuery]}
	if v := q.Get(spec.EngineSinceQuery); v != "" {
		at, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return spec.LedgerPick{}, fmt.Errorf("%w: since is a time, as RFC 3339 writes it", ErrInvalid)
		}
		pick.Since = at
	}
	return pick, nil
}

// counted is w, and how many bytes went through it.
type counted struct {
	w http.ResponseWriter
	n int
}

func (c *counted) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += n
	return n, err
}
