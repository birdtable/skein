package spec

import (
	"context"
	"encoding/json"
	"io"
)

// A fleet's ledger, read from skein-engine's socket: GET EngineLedgerPath
// with the query fleet, a project, and machine, one machine's name or none
// for every machine, and with a machine, after, a seq of its chain. The answer is the chain's lines as the ledger file
// holds them, and its trailer EngineLedgerEnd is EngineLedgerWhole once the
// last line is sent, so a chain read to its end is told from one cut short.
const (
	EngineLedgerPath  = "/ledger"
	EngineLedgerEnd   = "Skein-Ledger-End"
	EngineLedgerWhole = "whole"

	EngineMachineQuery = "machine"
	EngineAfterQuery   = "after"
)

// EngineLedger is a fleet's ledger as skein-engine's socket reads it from
// the fleet's database, the fleet owned or not; a fleet with no database has
// no line. Ledger writes to w the chain of machine in the
// fleet project, every machine's where machine is "", a line a row in
// machine and then seq order, as the ledger file holds its lines. A socket
// that does not answer is ErrEngineDown; an answer cut short is an error.
// LedgerAfter is Ledger of one machine from past seq after of its chain.
type EngineLedger interface { //nolint:iface // port: the engine's client implements it and the commands call it, outside this package
	Ledger(ctx context.Context, project, machine string, w io.Writer) error
	LedgerAfter(ctx context.Context, project, machine string, after uint64, w io.Writer) error
}

// EngineLedgerLine is POST EngineLedgerPath: Line, one line of the fleet
// Project's ledger as a JSON object with no seq and no hashes, to be sealed
// onto the chain of the machine it names.
type EngineLedgerLine struct {
	Contract int             `json:"contract"`
	Project  string          `json:"project"`
	Line     json.RawMessage `json:"line"`
}

// A LedgerRecorder keeps a ledger line: RecordLine seals line onto the
// chain of the machine it names, in the fleet project's ledger, and returns
// once it has committed, the fleet owned or not. A line the ledger does not
// take is ErrRefusedRow and a socket that does not answer ErrEngineDown; each
// leaves nothing written.
type LedgerRecorder interface { //nolint:iface // port: the store and the engine's client implement it
	RecordLine(ctx context.Context, project string, line []byte) error
}
