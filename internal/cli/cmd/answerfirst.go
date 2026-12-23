package cmd

// The line every typed command opens on: the fleet it is about to act on, the
// Engine's state, the fleet's agents counted and how many need a person. It
// reads what the Engine keeps, starts nothing and never reads the fleet live.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// countWithin is how long the count line waits for the Engine: every command
// waits for it, so it is short.
const countWithin = time.Second

// rosterHere is the roster of the folder a command runs in.
const rosterHere = "skein.toml"

// The Engine's state as the count line says it.
const (
	saysDown     = "Engine down"
	saysOther    = "Engine: another version"
	saysUnread   = "Engine unread"
	countsUnread = "counts unread"
)

// AnswerFirst prints the count line of the fleet whose roster is file, as ask
// picked it, and under it what picked the fleet where this folder did not. A
// roster that does not load has none: the command says what is wrong with it.
// It gives how many rows of the terminal that took, which skein agent's tree
// leaves free (StatusOptions.Above).
func AnswerFirst(ctx context.Context, d paths.Dirs, ask RosterAsk, file string) (rows int) {
	if EngineReadings == nil || d.State == "" {
		return 0
	}
	f, err := formation.Load(d, file)
	if err != nil {
		return 0
	}
	count, picked := countLine(ctx, d, f.Project), pickedLine(d, ask, file, f.Project)
	say := func() {
		con.Log("%s", con.Bold(f.Project)+"   "+count)
		if picked != "" {
			con.Log("%s", con.Note(picked))
		}
		con.Log("")
	}
	rows = printedRows(say)
	say()
	return rows
}

// countLine is project's agents counted, from the reading the Engine keeps:
// unread where it holds none young enough (R5). The Engine's state is before
// them where it is not up, as the app's bar says it.
func countLine(ctx context.Context, d paths.Dirs, project string) string {
	rr, ok := EngineReadings(d.State).(statusread.FleetReadings)
	if !ok {
		return saysUnread + " · " + countsUnread
	}
	ctx, cancel := context.WithTimeout(ctx, countWithin)
	defer cancel()
	asked := &onceRead{from: rr}
	k := statusread.KeptOf(ctx, asked, project, fleetNow())
	switch {
	case errors.Is(asked.err, spec.ErrEngineDown):
		return saysDown + " · " + countsUnread
	case errors.Is(asked.err, spec.ErrDoorMismatch):
		return saysOther + " · " + countsUnread
	case asked.err != nil:
		return saysUnread + " · " + countsUnread
	case k.Live && !k.Older:
		return countsUnread
	}
	var r StatusReport
	if err := json.Unmarshal(k.Reading.Report, &r); err != nil {
		return countsUnread
	}
	loop.SeedIndex(d, project, k.World) // the guards that hold a start are read past the worker's index, as status reads them
	line := contract.Tally(seenOf(d, project, r.Agents), false).Line()
	if k.Older {
		line += " · read " + fleetNow().Sub(k.Reading.At).Round(time.Second).String() + " ago"
	}
	return line
}

// onceRead keeps the error of the read it hands on, which KeptOf reads as no
// reading and the count line says apart: an Engine down, or unread.
type onceRead struct {
	from statusread.FleetReadings
	err  error
}

func (o *onceRead) Reading(ctx context.Context, project string) (spec.EngineReading, error) {
	got, err := o.from.Reading(ctx, project)
	o.err = err
	return got, err
}

// pickedLine is what picked project where it was not the folder the command
// runs in, and that folder's own fleet; "" where the folder picked it, where
// its own fleet is the same one, and where the only fleet registered was
// taken, which ResolveRoster says.
func pickedLine(d paths.Dirs, ask RosterAsk, file, project string) string {
	by := ""
	switch {
	case ask.FileSet:
		by = "--file"
	case ask.Project != "":
		by = "--fleet"
	case os.Getenv("SKEIN_FILE") != "": //nolint:forbidigo // as fleetVars reads it
		by = "SKEIN_FILE"
	default:
		for _, v := range fleetVars() {
			if v.value == project && file != ask.File {
				by = v.name
				break
			}
		}
	}
	if by == "" {
		return ""
	}
	here, err := formation.Load(d, rosterHere)
	switch {
	case err == nil && here.Project == project:
		return ""
	case err == nil:
		return "picked by " + by + " · this folder's fleet is " + here.Project
	case errors.As(err, new(*formation.NoRosterError)):
		return "picked by " + by + " · this folder has no fleet"
	}
	return "picked by " + by + " · this folder's fleet is unread"
}
