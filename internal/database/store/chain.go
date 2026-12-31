//go:build cgo

package store

// A write of a fleet's rows that records an action seals its ledger line
// here, in the write's own transaction: the line is the next link of
// its machine's chain as the transaction reads it, so it commits with the
// row it records or not at all, and writes batched into one commit chain in
// their order. The sealing is the ledger's own (facts/ledger's Seal):
// payload_digest is sha256 of the line's canonical payload, and hash is
// sha256 of prev_hash's bytes and then the digest's.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"time"

	redact "github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// chainSchema is the schema of a line the store seals: the ledger's 2, the
// line's place on its machine's chain.
const chainSchema = 2

// entryLine is a ledger line the store seals, its members named as
// facts/ledger's Line names them, before its three hashes.
type entryLine struct {
	Schema  int       `json:"schema"`
	At      time.Time `json:"at"`
	Project string    `json:"project"`
	Agent   string    `json:"agent,omitempty"`
	Action  string    `json:"action"`
	Reason  string    `json:"reason"`
	By      string    `json:"by,omitempty"`
	Ticket  string    `json:"ticket,omitempty"`
	Machine string    `json:"machine"`
}

// chainWrite seals e for project as the next link of e.Machine's chain in
// tx and writes it: its payload and its ledger row. Its reason is redacted
// before the digest, as every line the ledger keeps. A write that records
// an action calls it in its own transaction, before or after its row.
func chainWrite(ctx context.Context, tx *sql.Tx, project string, e spec.LedgerEntry) error {
	if project == "" || e.Machine == "" || e.Action == "" || e.At.IsZero() {
		return fmt.Errorf("%w: a ledger entry names no fleet, machine, action or time: %+v", ErrRefusedLine, e)
	}
	b, err := json.Marshal(entryLine{
		Schema: chainSchema, At: e.At.UTC().Truncate(time.Microsecond), Project: project, Agent: e.Agent,
		Action: e.Action, Reason: redact.Shapes().String(e.Reason), By: e.By, Ticket: e.Ticket, Machine: e.Machine,
	})
	if err != nil {
		return err
	}
	members := map[string]jsontext.Value{}
	if err := json.Unmarshal(b, &members); err != nil {
		return err
	}
	_, err = chainMembers(ctx, tx, members)
	return err
}

// chainMembers writes the line members are, which name its machine, as the
// next link of that machine's chain in tx: its seq set, then its payload
// and its ledger row. It is the line as sealed.
func chainMembers(ctx context.Context, tx *sql.Tx, members map[string]jsontext.Value) (sealedLine, error) {
	var machine string
	if err := json.Unmarshal(members[memberMachine], &machine); err != nil {
		return sealedLine{}, fmt.Errorf("%w: a ledger line's machine is no string", ErrRefusedLine)
	}
	was, err := headOf(ctx, tx, machine)
	if err != nil {
		return sealedLine{}, err
	}
	members[memberSeq] = jsontext.Value(strconv.FormatUint(was.Seq+1, 10))
	b, err := json.Marshal(members)
	if err != nil {
		return sealedLine{}, err
	}
	payload := jsontext.Value(b)
	if err := payload.Canonicalize(); err != nil {
		return sealedLine{}, err
	}
	row, err := rowOf(members)
	if err != nil {
		return sealedLine{}, err
	}
	prev := chainedOnto(was)
	digest, hash := sealOnto(unhex(prev), payload)
	l := sealedLine{payload: payload, digest: digest, prev: prev, hash: hash, row: row}
	return l, putRow(ctx, tx, l)
}

// sealOnto is a line's payload_digest and hash, as lowercase hex: sha256 of
// payload, and sha256 of prev and then the digest's bytes.
func sealOnto(prev, payload []byte) (digest, hash string) {
	d := sha256.Sum256(payload)
	h := sha256.Sum256(append(append([]byte{}, prev...), d[:]...))
	return hex.EncodeToString(d[:]), hex.EncodeToString(h[:])
}

// orchestratorMoved is the line o's put records, and whether it records
// one: where o's place or machine is not the one the fleet held, or the
// fleet held none. The line is on o's machine's chain, or, for a place with
// no machine, the machine it was handed from, or else the place's own.
func orchestratorMoved(ctx context.Context, tx *sql.Tx, o spec.Orchestrator) (spec.LedgerEntry, bool, error) {
	var place string
	var machine sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT place, machine FROM fleet_orchestrator WHERE project = ?`, o.Project).Scan(&place, &machine)
	was := "none"
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return spec.LedgerEntry{}, false, fmt.Errorf("read %s's orchestrator: %w", o.Project, err)
	case place == o.Place && machine.String == o.Machine:
		return spec.LedgerEntry{}, false, nil
	default:
		was = placeWords(place, machine.String)
	}
	on := cmp.Or(o.Machine, o.HandedFrom, o.Place)
	return spec.LedgerEntry{Machine: on, At: o.Since, Action: spec.LedgerOrchestrator,
		Reason: placeWords(o.Place, o.Machine) + ", was " + was}, true, nil
}

// placeWords is a place in words: "machine box", or the place alone.
func placeWords(place, machine string) string {
	if machine == "" {
		return place
	}
	return place + " " + machine
}
