package door

// A fleet's ledger, written and read. POST LedgerPath is one line to
// record (spec.EngineLedgerLine), sealed and committed by the fleet's one
// writer before it is answered, as every write of its rows is. GET LedgerPath?fleet=<project>[&machine=<name>]
// answers the chain of the machine, or of every machine where none is
// named, in the fleet's database, a line a row as the ledger file holds its
// lines (Rows' LedgerLines). It reads only: the chain's check is the
// caller's, over what it is sent. The lines are sent as they are read, and
// the trailer spec.EngineLedgerEnd is set to spec.EngineLedgerWhole once
// the last is, so an answer cut short by a fault after its first line is
// told from a whole one. A fault before any line is refused as every call's.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// LedgerPath is the ledger's write and read.
const LedgerPath = spec.EngineLedgerPath

// ledgerRoutes adds the ledger's write and read to mux, the fleets k owns.
func ledgerRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, LedgerPath, func(m *spec.EngineLedgerLine) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineLedgerLine) error {
			return r.RecordLine(ctx, m.Project, m.Line)
		})
	mux.HandleFunc("GET "+LedgerPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		rows, err := k.Rows(q.Get(spec.EngineFleetQuery))
		if err != nil {
			refused(w, err)
			return
		}
		w.Header().Set("Trailer", spec.EngineLedgerEnd)
		w.Header().Set("Content-Type", "application/x-ndjson")
		sent := &counted{w: w}
		if err := rows.LedgerLines(r.Context(), q.Get("machine"), sent); err != nil {
			if sent.n == 0 {
				w.Header().Del("Trailer")
				refused(w, err)
			}
			return
		}
		w.Header().Set(spec.EngineLedgerEnd, spec.EngineLedgerWhole)
	})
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
