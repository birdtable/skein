package spec

import (
	"context"
	"io"
)

// A fleet's ledger, read from skein-engine's socket: GET EngineLedgerPath
// with the query fleet, a project, and machine, one machine's name or none
// for every machine. The answer is the chain's lines as the ledger file
// holds them, and its trailer EngineLedgerEnd is EngineLedgerWhole once the
// last line is sent, so a chain read to its end is told from one cut short.
const (
	EngineLedgerPath  = "/ledger"
	EngineLedgerEnd   = "Skein-Ledger-End"
	EngineLedgerWhole = "whole"
)

// EngineLedger is a fleet's ledger as skein-engine's socket reads it from
// the fleet's database. Ledger writes to w the chain of machine in the
// fleet project, every machine's where machine is "", a line a row in
// machine and then seq order, as the ledger file holds its lines. A socket
// that does not answer is ErrEngineDown; an answer cut short is an error.
type EngineLedger interface { //nolint:iface // port: the engine's client implements it and the commands call it, outside this package
	Ledger(ctx context.Context, project, machine string, w io.Writer) error
}
