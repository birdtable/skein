package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// anchorDoor is an Engine whose chain stands at head, keeping each row put.
type anchorDoor struct {
	head spec.Head
	rows []spec.AnchorRow
}

func (d *anchorDoor) AnchorState(context.Context, string, string) (spec.AnchorState, error) {
	out := spec.AnchorState{Head: d.head}
	if n := len(d.rows); n > 0 {
		out.Last = &d.rows[n-1]
	}
	return out, nil
}

func (d *anchorDoor) PutAnchor(_ context.Context, _ string, row spec.AnchorRow) error {
	d.rows = append(d.rows, row)
	return nil
}

func (d *anchorDoor) Anchors(context.Context, string, string) ([]spec.AnchorRow, error) {
	return d.rows, nil
}

// madeUpService is a timestamp service that fails while down is set.
type madeUpService struct{ down bool }

func (s *madeUpService) Anchor(_ context.Context, h spec.Head) (spec.Receipt, error) {
	if s.down {
		return spec.Receipt{}, errors.New("the service answered 503")
	}
	return spec.Receipt{Head: h, Anchor: "tsa"}, nil
}

func (*madeUpService) Verify(context.Context, spec.Head, spec.Receipt) error { return nil }

// The worker's round writes one anchor, then a gap with its reason when the
// service fails, then one anchor after it; a roster that names no anchor
// makes no call.
//
// What it costs when this fails: a fleet set to anchor its chain holds
// none, or one that never asked sends its head outside.
func TestTheWorkersRoundAnchorsTheChain(t *testing.T) { //nolint:paralleltest // serial: it sets anchoring's wiring
	dir := isolate.TempDir(t)
	load := func(record string) *formation.Formation {
		f, err := rostertree.ParseRoster(filepath.Join(dir, "skein.toml"), []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n"+record+"[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	door, service := &anchorDoor{head: spec.Head{Seq: 1, Hash: "aa"}}, &madeUpService{}
	wasDoor, wasTo, wasKeep := anchoring.Door, anchoring.Anchors, anchoring.Keep
	t.Cleanup(func() { anchoring.Door, anchoring.Anchors, anchoring.Keep = wasDoor, wasTo, wasKeep })
	anchoring.Door = func(string) spec.EngineAnchors { return door }
	asked := 0
	anchoring.Anchors = map[string]func(string, string) (spec.Anchor, error){formation.AnchorService: func(string, string) (spec.Anchor, error) {
		asked++
		return service, nil
	}}
	anchoring.Keep = func(string) func(context.Context, spec.Receipt) (string, error) {
		return func(context.Context, spec.Receipt) (string, error) { return "kept", nil }
	}
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	c := &crew{Roster: load("")}
	c.Dirs.State = dir
	c.Now = func() time.Time { return now }
	c.Rows = &agentrows.Sender{Machine: "box"} // only the Engine's worker sends rows
	after := rowsAfter(t.Context(), &c, anchorsWith(t.Context(), nil))
	unapplied := errors.New("not applied") // anchored all the same, and no rows sent
	after("timer", plan.Plan{}, unapplied)
	if asked != 0 || len(door.rows) != 0 {
		t.Fatalf("no anchor named: asked %d, rows %+v", asked, door.rows)
	}
	c.Roster = load("[record]\nanchor = { to = \"https://tsa.example.com/stamp\" }\n")
	for i, down := range []bool{false, true, false} {
		service.down = down
		door.head = spec.Head{Seq: uint64(i + 1), Hash: "aa"}
		after("timer", plan.Plan{}, unapplied)
		now = now.Add(25 * time.Hour)
	}
	if len(door.rows) != 3 || door.rows[0].Receipt != "kept" || door.rows[1].Reason == "" || door.rows[1].Receipt != "" || door.rows[2].Receipt != "kept" {
		t.Fatalf("rows %+v, want an anchor, a gap with its reason, an anchor", door.rows)
	}
}
