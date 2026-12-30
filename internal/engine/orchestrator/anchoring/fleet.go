package anchoring

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// fleetLimit bounds one round's anchoring, which the fleet's next round
// waits for.
const fleetLimit = 30 * time.Second

// Door is the client of the anchors on skein-engine's socket in a state
// folder, nil where none is wired.
var Door func(state string) spec.EngineAnchors //nolint:gochecknoglobals // the binary's wiring

// Anchors makes the anchor [record] anchor's to names, by its kind. name is
// this machine and fleet, for an anchor that names its files.
var Anchors = map[string]func(to, name string) (spec.Anchor, error){} //nolint:gochecknoglobals // the binary's wiring, a kind a file

// Keep keeps each receipt in folder and answers the pointer its row holds,
// nil where none is wired.
var Keep func(folder string) func(context.Context, spec.Receipt) (string, error) //nolint:gochecknoglobals // the binary's wiring

// A Setting is the roster's [record] anchor as a round runs it, converted
// from the roster's AnchorSetting by its caller: the kind of thing To names,
// "" where the roster names no anchor or none skein knows, and how long
// between sends.
type Setting struct {
	Kind, To string
	Every    time.Duration
}

// A Fleet is one fleet's chain on this machine, as its roster says to
// anchor it. State is skein's state folder.
type Fleet struct {
	Setting                 Setting
	Project, Machine, State string
	Now                     func() time.Time
	Next                    func(time.Time) // Round's
}

// Run is one round over the wiring: nothing where the roster names no anchor
// or none of its kind is wired.
func (f Fleet) Run(ctx context.Context) error {
	a := f.Setting
	if a.Kind == "" || Door == nil || Keep == nil || Anchors[a.Kind] == nil {
		return nil
	}
	anchor, err := Anchors[a.Kind](a.To, f.Machine+"-"+f.Project)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, fleetLimit)
	defer cancel()
	return Round{Machine: f.Machine, Anchor: anchor, Kind: a.Kind, Every: a.Every, Keep: Keep(filepath.Join(f.State, "anchors", f.Project)),
		Record: socketRecord{Door(f.State), f.Project}, Now: f.Now, Next: f.Next}.Run(ctx)
}

// socketRecord is one fleet's anchors on the socket, as a round reads them.
type socketRecord struct {
	door    spec.EngineAnchors
	project string
}

func (s socketRecord) AnchorState(ctx context.Context, machine string) (spec.AnchorState, error) {
	return s.door.AnchorState(ctx, s.project, machine)
}

func (s socketRecord) PutAnchor(ctx context.Context, row spec.AnchorRow) error {
	return s.door.PutAnchor(ctx, s.project, row)
}
