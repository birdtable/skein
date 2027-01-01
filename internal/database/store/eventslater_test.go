//go:build cgo

package store

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A take-in's events are one transaction below the requests, one of them
// already kept staying one row beside the others' new ones, and where one is
// refused none of them is written.
//
// What it costs when this fails: a take-in tried again after an answer that
// was lost keeps an event twice or none of the new ones, or a refusal of one
// says nothing of the others, whose files are then taken away.
func TestATakeInsEventsAreOneTransactionWhereOneIsHeldAlready(t *testing.T) {
	t.Parallel()
	ctx, w := t.Context(), fleetWriter(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	ev := func(id string, i int) spec.EventPut {
		return spec.EventPut{Event: spec.SpoolEvent{ID: id, TS: at.Add(time.Duration(i) * time.Second), Project: "acme", Agent: "builder-2",
			Session: "s1", Kind: "claude.PostToolUse", Src: spec.SrcHook, Data: map[string]any{"tool_name": "Read"}}}
	}
	kept := func() []string {
		t.Helper()
		rows, err := w.s.db.QueryContext(ctx, `SELECT id FROM events ORDER BY "at"`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if err := w.PutEventLater(ctx, ev("e2", 2).Event, nil); err != nil {
		t.Fatal(err)
	}
	before := w.Commits()
	if err := w.PutEventsLater(ctx, []spec.EventPut{ev("e1", 1), ev("e2", 2), ev("e3", 3)}); err != nil {
		t.Fatal(err)
	}
	if n := w.Commits() - before; n != 1 {
		t.Errorf("three events took %d transactions, want 1", n)
	}
	bad := ev("e5", 5)
	bad.Event.Kind = ""
	if err := w.PutEventsLater(ctx, []spec.EventPut{ev("e4", 4), bad}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a take-in with an event the record refuses: %v", err)
	}
	if got := kept(); !slices.Equal(got, []string{"e1", "e2", "e3"}) {
		t.Errorf("kept %q, want e1, e2 and e3 once each", got)
	}
}
