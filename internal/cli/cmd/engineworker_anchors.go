package cmd

// The Engine's worker's anchoring: after each of its fleet's rounds, the
// head of this machine's chain sent to the anchor the roster names, when its
// cadence is due. It reads and writes through skein-engine's socket, and a
// failure is said and never stops the rounds (R9).

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// anchorLimit bounds one round's anchoring, which the fleet's next round
// waits for.
const anchorLimit = 30 * time.Second

// EngineAnchors is the client of the anchors on skein-engine's socket in a
// state folder, nil where none is wired.
var EngineAnchors func(state string) spec.EngineAnchors //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// Anchors makes the anchor [record] anchor's to names, by its kind. name is
// this machine and fleet, for an anchor that names its files.
var Anchors = map[string]func(to, name string) (spec.Anchor, error){} //nolint:gochecknoglobals // the binary's wiring, a kind a file

// KeepReceipts keeps each receipt in folder and answers the pointer its row
// holds, nil where none is wired.
var KeepReceipts func(folder string) func(context.Context, spec.Receipt) (string, error) //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// fleetAnchors is one fleet's anchors on the socket, as a round reads them.
type fleetAnchors struct {
	door    spec.EngineAnchors
	project string
}

func (f fleetAnchors) AnchorState(ctx context.Context, machine string) (spec.AnchorState, error) {
	return f.door.AnchorState(ctx, f.project, machine)
}

func (f fleetAnchors) PutAnchor(ctx context.Context, row spec.AnchorRow) error {
	return f.door.PutAnchor(ctx, f.project, row)
}

// anchorRound is one round's anchoring for c's fleet: nothing where its
// roster names no anchor.
func anchorRound(ctx context.Context, c *crew) error {
	a := c.Roster.Anchoring()
	if a == nil || EngineAnchors == nil || KeepReceipts == nil || Anchors[a.Kind()] == nil {
		return nil
	}
	machine, project := spool.LocalMachine(), c.Roster.Project
	anchor, err := Anchors[a.Kind()](a.To, machine+"-"+project)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, anchorLimit)
	defer cancel()
	return anchoring.Round{Machine: machine, Anchor: anchor, Kind: a.Kind(), Every: a.Interval(), Keep: KeepReceipts(filepath.Join(c.Dirs.State, "anchors", project)),
		Record: fleetAnchors{EngineAnchors(c.Dirs.State), project}, Now: c.Now}.Run(ctx)
}

// anchorAfter is told each watch round's end, after next: in the Engine's
// worker, the one watch that sends rows, it anchors, whether or not the
// round applied its plan. What failed is said when it changes.
func anchorAfter(ctx context.Context, fl **crew, next func(string, plan.Plan, error)) func(string, plan.Plan, error) {
	said := ""
	return func(why string, p plan.Plan, err error) {
		next(why, p, err)
		c := *fl
		if c.Rows == nil || ctx.Err() != nil {
			return
		}
		now := ""
		if failed := anchorRound(ctx, c); failed != nil {
			now = failed.Error()
		}
		switch {
		case now == said:
		case now != "":
			ui.Warn("the chain was not anchored, and the next round tries again: %s", now)
		default:
			con.Info("the chain's anchoring works again")
		}
		said = now
	}
}
