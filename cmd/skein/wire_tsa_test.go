package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/anchor/receipts"
	"github.com/birdtable/skein/internal/adapters/anchor/tsa"
	"github.com/birdtable/skein/internal/adapters/anchor/tsa/testdata"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// chainDoor stands for the Engine's anchors: the head it is told, and the
// rows put through it.
type chainDoor struct {
	head spec.Head
	rows []spec.AnchorRow
}

func (d *chainDoor) AnchorState(context.Context, string, string) (spec.AnchorState, error) {
	s := spec.AnchorState{Head: d.head}
	if n := len(d.rows); n > 0 {
		s.Last = &d.rows[n-1]
	}
	return s, nil
}

func (d *chainDoor) PutAnchor(_ context.Context, _ string, row spec.AnchorRow) error {
	d.rows = append(d.rows, row)
	return nil
}

func (d *chainDoor) Anchors(context.Context, string, string) ([]spec.AnchorRow, error) {
	return d.rows, nil
}

// A fleet whose [record] anchor names a time stamp service is anchored
// through the program's own wiring: the service is asked, its token is kept
// where the row says and checks against its authority, and a service that
// fails leaves a gap with the reason.
//
// What it costs when this fails: the adapter and the round each pass their
// own tests, and the program asks no service at all.
func TestTheWiredTimeStampServiceAnchorsAFleet(t *testing.T) { //nolint:paralleltest // serial: it sets anchoring's door
	ca, err := testdata.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	service := &testdata.Service{CA: ca, Mode: testdata.Grant}
	srv := httptest.NewServer(service)
	t.Cleanup(srv.Close)
	door := &chainDoor{head: spec.Head{Seq: 1, Hash: strings.Repeat("a", 64)}}
	was := anchoring.Door
	t.Cleanup(func() { anchoring.Door = was })
	anchoring.Door = func(string) spec.EngineAnchors { return door }

	state, now := isolate.TempDir(t), time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	fleet := anchoring.Fleet{
		Setting: anchoring.Setting{Kind: formation.AnchorService, To: srv.URL, Every: formation.DefaultAnchorEvery}, Project: "acme", Machine: "box", State: state,
		Now: func() time.Time { return now },
	}
	if err := fleet.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	service.Mode = testdata.ServerError
	door.head = spec.Head{Seq: 2, Hash: strings.Repeat("b", 64)}
	now = now.Add(formation.DefaultAnchorEvery)
	if err := fleet.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if len(door.rows) != 2 {
		t.Fatalf("rows: %+v, want an anchor and a gap", door.rows)
	}
	got, gap := door.rows[0], door.rows[1]
	if got.Kind != formation.AnchorService || got.Reason != "" {
		t.Fatalf("the first row is %+v, want a receipt from the service", got)
	}
	kept, err := receipts.Folder(filepath.Join(state, "anchors", "acme")).Read(got.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tsa.Verify(kept.Proof, got.Head.Hash, ca.Roots); err != nil {
		t.Errorf("the kept token does not check against the service's authority: %v", err)
	}
	if gap.Receipt != "" || !strings.Contains(gap.Reason, string(tsa.HTTPStatus)) || gap.Head != door.head {
		t.Errorf("the second row is %+v, want a gap over line 2 that says %s", gap, tsa.HTTPStatus)
	}
}
