package cmd

// The line every typed command opens on: the fleet it is about to act on, the
// Engine's state, the fleet's agents counted and how many need a person. It
// reads what the Engine keeps, starts nothing and never reads the fleet live.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// countWithin is how long the count line waits for the Engine: every command
// waits for it, so it is short.
const countWithin = time.Second

// rosterHere is the roster of the folder a command runs in, as RosterHere
// takes it.
const rosterHere = "skein.toml"

// The Engine's state as the count line says it, as the app's bar and its page do.
const (
	saysNever  = "Engine not started"
	saysDown   = "Engine down"
	saysOther  = "Engine: another version"
	saysUnread = "Engine unread"
)

// AnswerFirst prints the count line of the fleet whose roster is file, as ask
// picked it, and under it what picked the fleet where this folder did not. A
// fleet whose files do not load has none, nor has a command that names an agent
// the fleet does not have: the command says what is wrong.
// A command whose own first line counts the fleet (ask.Counts) has the line
// under it alone. It gives how many rows of the terminal that took, which skein agent's tree
// leaves free (StatusOptions.Above).
func AnswerFirst(ctx context.Context, d paths.Dirs, ask RosterAsk, file string) (rows int) {
	if EngineReadings == nil || d.State == "" {
		return 0
	}
	f, err := rostertree.LoadRoster(d, file)
	if err != nil {
		return 0
	}
	if misread(d, file, ask.Names) {
		return 0
	}
	count, picked := "", pickedLine(d, ask, file, f.Project)
	if !ask.Counts {
		count = countLine(ctx, d, f.Project, full{ask.Starts, f.Cap})
	} else if picked == "" {
		return 0
	}
	say := func() {
		if !ask.Counts {
			con.Log("%s", strings.TrimSuffix(con.Bold(f.Project)+"   "+count, "   "))
		}
		if picked != "" {
			con.Log("%s", con.Note(picked))
		}
		con.Log("")
	}
	rows = printedRows(say)
	say()
	return rows
}

// misread is whether the command ends on an error of its line or of the fleet's
// files: one of them does not load, or name, "" for none, is no agent and no kind.
func misread(d paths.Dirs, file, name string) bool {
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return true
	}
	t, err := rostertree.LoadKept(rostertree.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil || name == "" {
		return err != nil
	}
	_, err = t.Resolve(name)
	return errors.Is(err, roster.ErrNoAgent)
}

// countLine is project's agents counted, from the reading the Engine keeps, or
// the Engine's state where it is not up, as the app's bar says it: that is why
// nothing was counted. "" is an Engine that is up and holds no reading young
// enough: a count is never guessed (R5), so the fleet's name is all there is.
func countLine(ctx context.Context, d paths.Dirs, project string, at full) string {
	rr, ok := EngineReadings(d.State).(statusread.FleetReadings)
	if !ok {
		return saysUnread
	}
	ctx, cancel := context.WithTimeout(ctx, countWithin)
	defer cancel()
	asked := &onceRead{from: rr}
	k := statusread.KeptOf(ctx, asked, project, fleetNow())
	switch {
	case errors.Is(asked.err, spec.ErrEngineNeverRan): // an ErrEngineDown too
		return saysNever
	case errors.Is(asked.err, spec.ErrEngineDown):
		return saysDown
	case errors.Is(asked.err, spec.ErrDoorMismatch):
		return saysOther
	case asked.err != nil:
		return saysUnread
	case k.Live && !k.Older:
		return ""
	}
	var r StatusReport
	if err := json.Unmarshal(k.Reading.Report, &r); err != nil {
		return ""
	}
	keepCounted(d, project, k.Reading, workingSince(r.Agents))
	seen := countedOf(d, project, r.Agents, k.World)
	c := contract.Tally(seen, false)
	line := c.Line()
	if at.holds(r.Agents, seen, c) {
		line = fmt.Sprintf("%d running · share %d", c.Running, at.share)
	}
	if atRest(c) && !k.Older {
		return restingLine(project, con.Width())
	}
	if k.Older {
		line += " · read " + fleetNow().Sub(k.Reading.At).Round(time.Second).String() + " ago"
	}
	return line
}

// full is a start's agent and its fleet's share of this computer, for a count
// line that says why the start will wait.
type full struct {
	starts string
	share  int
}

// holds is whether the fleet, counted as c, is at its share and the agent to
// start is one of agents that doesn't run: seen is each as the count takes it.
func (f full) holds(agents []AgentStatus, seen []contract.Seen, c contract.Count) bool {
	i := slices.IndexFunc(agents, func(a AgentStatus) bool { return a.Name == f.starts })
	return i >= 0 && i < len(seen) && f.share > 0 && c.Running >= f.share && contract.Tally(seen[i:i+1], false).Running == 0
}

// workingSince is since when each of agents that works has, as its Engine row
// says it: none for one whose row says another state than was read (R5).
func workingSince(agents []AgentStatus) map[string]time.Time {
	out := map[string]time.Time{}
	for _, a := range agents {
		if a.Engine != nil && a.State == string(contract.Working) && a.Engine.State == a.State && !a.Engine.Since.IsZero() {
			out[a.Name] = a.Engine.Since
		}
	}
	return out
}

// atRest is a fleet with every agent off: none up, queued, down, unread or
// waiting on a person.
func atRest(c contract.Count) bool {
	return c.Off > 0 && c == contract.Count{Off: c.Off}
}

// restingWide is the cell the Engine's state ends at on a resting fleet's line,
// where the screen is that wide.
const restingWide = 70

// restingLine is project's count line after its name when it is at rest: the
// Engine answered, so it is up, said at the right of a screen width cells wide,
// 0 where that is unknown.
func restingLine(project string, width int) string {
	const rests, up, gap = "nothing running", "Engine up", 3
	to := restingWide
	if width > 0 {
		to = min(to, width)
	}
	return rests + strings.Repeat(" ", max(to-len(project)-gap-len(rests)-len(up), gap)) + up
}

// countedOf is seenOf with the guards that hold a start as world, the reading's
// own, had them: the counts are that reading's, so the line asks for no ledger,
// and this process's index stays where the command's one read of it starts
// (ledgerOnce). A world that keeps no index has them read as status does.
func countedOf(d paths.Dirs, project string, agents []AgentStatus, world json.RawMessage) []contract.Seen {
	holding, ok := loop.HoldsIn(world)
	if !ok {
		return seenOf(d, project, agents)
	}
	seen, _ := seenHeld(d, project, agents, holding, nil)
	return seen
}

// counted is the reading the count line took, for the send it is the first
// line of, which would ask for the same one again.
var counted struct { //nolint:gochecknoglobals // one run's, handed from its first line to its own read
	sync.Mutex
	state, project string
	got            *spec.EngineReading
	working        map[string]time.Time // since when each agent that works has
	at             time.Time
}

// countedYoung is how long after the count line a send may still take its
// reading: past it, a newer one is asked for. The world in it is judged by its
// own age and the ledger past it all the same (loop.Crew.ReadKept).
const countedYoung = 5 * time.Second

// keepCounted keeps got, project's reading, for takeCounted.
func keepCounted(d paths.Dirs, project string, got spec.EngineReading, working map[string]time.Time) {
	counted.Lock()
	defer counted.Unlock()
	counted.state, counted.project, counted.got, counted.at = d.State, project, &got, fleetNow()
	counted.working = working
}

// countedWorking is since when name has worked, as the count line read it of
// project within countedYoung, zero where it did not.
func countedWorking(d paths.Dirs, project, name string) time.Time {
	counted.Lock()
	defer counted.Unlock()
	if counted.state != d.State || counted.project != project || fleetNow().Sub(counted.at) > countedYoung {
		return time.Time{}
	}
	return counted.working[name]
}

// takeCounted is the reading the count line took of project within
// countedYoung, once: nil after that, for another fleet and where there is none.
func takeCounted(d paths.Dirs, project string) *spec.EngineReading {
	counted.Lock()
	defer counted.Unlock()
	got := counted.got
	counted.got = nil
	if counted.state != d.State || counted.project != project || fleetNow().Sub(counted.at) > countedYoung {
		return nil
	}
	return got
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
	here, err := rostertree.LoadRoster(d, cmp.Or(RosterHere(d, rosterHere), rosterHere))
	switch {
	case err == nil && here.Project == project:
		return ""
	case err == nil:
		return "picked by " + by + " · this folder's fleet is " + here.Project
	case errors.As(err, new(*rostertree.NoRosterError)):
		return "picked by " + by + " · this folder has no fleet"
	}
	return "picked by " + by + " · this folder's fleet is unread"
}
