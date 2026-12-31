package queries

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	day  = 24 * time.Hour
	week = 7 * day
)

// Machine is this computer.
type Machine struct {
	Machine string             `json:"machine"`
	Held    []spec.RoomHolding `json:"held,omitempty"`
	Fleets  int                `json:"fleets"` // those it lists
}

// A Line is one ledger line, as it was sealed.
type Line = json.RawMessage

func computer(ctx context.Context, db Databases, _ Ask, out *Answer) error {
	listed, err := db.Machine.Projects(ctx)
	if err != nil {
		return fmt.Errorf("read the fleets this computer lists: %w", err)
	}
	held, err := db.Machine.RoomHeld(ctx, db.Host)
	if err != nil {
		return fmt.Errorf("read what is held of this computer: %w", err)
	}
	out.Computer = &Machine{Machine: db.Host, Held: held, Fleets: len(listed)}
	return nil
}

func history(ctx context.Context, db Databases, a Ask, out *Answer) error {
	rows, err := listed(ctx, db, a.Fleet, out)
	if err != nil {
		return err
	}
	since := a.Since
	if since.IsZero() {
		since = out.AsOf.Add(-day)
	}
	var b bytes.Buffer
	if err := rows.LedgerPicked(ctx, db.Host, spec.LedgerPick{Since: since, Actions: a.Actions}, &b); err != nil {
		return err
	}
	for line := range bytes.Lines(b.Bytes()) {
		if line = bytes.TrimSpace(line); len(line) > 0 {
			out.History = append(out.History, Line(line))
		}
	}
	return nil
}

func usage(ctx context.Context, db Databases, a Ask, out *Answer) error {
	rows, err := listed(ctx, db, a.Fleet, out)
	if err != nil {
		return err
	}
	got, err := rows.Usage(ctx, spec.UsageAsk{Project: a.Fleet, Day: out.AsOf.Add(-day), Week: out.AsOf.Add(-week), To: out.AsOf})
	if err != nil {
		return err
	}
	out.Usage = &got
	return nil
}
