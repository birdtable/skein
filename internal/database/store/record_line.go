//go:build cgo

package store

// A line a command or a hook records: it comes unsealed, and the store
// seals it as the next link of its machine's chain in the writer's own
// transaction. Every member it came with is in the payload kept for it, so
// the line reads back whole.

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/agentmarks"
	redact "github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The members of a line the store reads or sets beside its row's columns.
const (
	memberSchema  = "schema"
	memberProject = "project"
	memberReason  = "reason"
)

// RecordLine seals line, a ledger line of the fleet project with no place
// on a chain, onto its machine's chain and writes it. A line that names
// another project, no machine, action or time, or already holds a seq or a
// hash, is spec.ErrRefusedRow.
func (s *Store) RecordLine(ctx context.Context, project string, line []byte) error {
	return s.commit(ctx, []write{recordWrite(project, line, nil)})[0]
}

// RecordLine is Store's RecordLine, made by the writer: lines recorded at
// once chain in the order their writes run.
func (w *Writer) RecordLine(ctx context.Context, project string, line []byte) error {
	_, err := w.SealLine(ctx, project, line)
	return err
}

// SealLine is RecordLine, and answers with the line as the ledger holds it,
// the bytes LedgerAfter writes for it. A line sent again that was stored the
// first time answers none: the ledger holds it, so its answer is not kept a
// second time beside the message's number.
//
// A start, resume, adoption, park or close moves its agent's agent_state row
// in the same transaction, worked out before it (agent_moves.go).
func (w *Writer) SealLine(ctx context.Context, project string, line []byte) ([]byte, error) {
	members, err := unsealed(project, line)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
	}
	var as []byte
	wr := recordWrite(project, line, &as)
	if m, agent, moves := agentmarks.OfLine(members); moves {
		err = w.changing(ctx, []agentMove{{project: project, agent: agent, mark: m}}, func(states []spec.AgentStateChange, told func(error)) error {
			return w.queueTold(ctx, "", changingStates(states, wr), told)
		})
	} else {
		err = w.queue(ctx, wr)
	}
	if err != nil {
		return nil, err // the write may still run, so as is not read
	}
	return as, nil
}

// recordWrite seals line and writes it, and leaves it in as as the ledger
// holds it; nil keeps none.
func recordWrite(project string, line []byte, as *[]byte) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		members, err := unsealed(project, line)
		if err != nil {
			return fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
		}
		l, err := chainMembers(ctx, tx, members)
		if err != nil || as == nil {
			return err
		}
		*as, err = l.held()
		return err
	}
}

// unsealed is line's members, ready to be chained: its reason redacted, as
// every line the ledger keeps, and its schema the chain's.
func unsealed(project string, line []byte) (map[string]jsontext.Value, error) {
	members := map[string]jsontext.Value{}
	if !jsontext.Value(line).IsValid() || json.Unmarshal(line, &members) != nil {
		return nil, fmt.Errorf("%w: a ledger line is one JSON object, no name twice", ErrRefusedLine)
	}
	for _, k := range []string{memberSeq, keyDigest, keyPrev, keyHash} {
		if _, ok := members[k]; ok {
			return nil, fmt.Errorf("%w: a line to record already holds %s", ErrRefusedLine, k)
		}
	}
	var of, machine, action, reason string
	for k, to := range map[string]*string{memberProject: &of, memberMachine: &machine, memberAction: &action, memberReason: &reason} {
		if v, ok := members[k]; ok && json.Unmarshal(v, to) != nil {
			return nil, fmt.Errorf("%w: a ledger line's %s is no string", ErrRefusedLine, k)
		}
	}
	if of == "" || of != project || machine == "" || action == "" || members[memberAt] == nil {
		return nil, fmt.Errorf("%w: a line recorded for %q names project %q, machine %q and action %q, and needs all three and a time", ErrRefusedLine, project, of, machine, action)
	}
	masked, err := json.Marshal(redact.Shapes().String(reason))
	if err != nil {
		return nil, err
	}
	members[memberReason] = masked
	members[memberSchema] = jsontext.Value(fmt.Sprint(chainSchema))
	return members, nil
}
