//go:build cgo

package store

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A turn end's refused call comes back from the rows and from the kept state,
// as it was put.
//
// What it costs when this fails: status says nothing of a refusal, or says it
// only until the Engine restarts.
func TestARefusedCallComesBackFromTheRowsAndTheKeptState(t *testing.T) {
	t.Parallel()
	now := time.Now()
	w := fleetWriter(t)
	q := hookAsks(now)[0]
	at := now.Add(-time.Minute).UTC().Truncate(time.Second)
	e := spec.SpoolEvent{ID: "r1", Project: "acme", Src: "hook", Kind: spec.SpoolTurnEnd, Session: "s1", Agent: "builder-2", TS: at,
		Data: map[string]any{"refused": map[string]any{"tool": "Bash", "rule": "acme-rule", "at": at}}}
	if _, ok, err := w.keptHooks(t.Context(), q); err != nil || !ok {
		t.Fatalf("the state is not read: %v %v", ok, err)
	}
	put(t, w, e)
	for name, read := range map[string]func() ([]spec.LastHook, error){
		"kept": func() ([]spec.LastHook, error) { rows, _, err := w.keptHooks(t.Context(), q); return rows, err },
		"rows": func() ([]spec.LastHook, error) { return w.readLastHooks(t.Context(), q) },
	} {
		rows, err := read()
		if err != nil || len(rows) != 1 || rows[0].Refused == nil || rows[0].Refused.Tool != "Bash" ||
			rows[0].Refused.Rule != "acme-rule" || !rows[0].Refused.At.Equal(at) {
			t.Errorf("%s: %+v %v, want the refused call", name, rows, err)
		}
	}
}
