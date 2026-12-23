package loop

// A round's world, kept for the commands that plan between rounds. What a
// read costs most (what the launcher holds, the machine's sessions,
// the runtime's own list and records, and the tickets and folders behind a
// stand-down and a sweep) is taken from the worker's last round while it is
// young and the ledger has not moved since, and read live otherwise. A
// snapshot only ever makes what was read older: one that left anything
// unread is never kept (R5).

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A Snapshot is what a read observed at At, with the ledger at its lines
// and bad lines then.
type Snapshot struct {
	At        time.Time                `json:"at"`
	Lines     int                      `json:"lines"`
	Bad       int                      `json:"bad"`
	Observed  map[string]plan.Observed `json:"observed"`
	Fleet     contract.Fleet           `json:"fleet"`
	Boot      time.Time                `json:"boot"`
	Unbooted  string                   `json:"boot_unread,omitempty"`
	Instances []string                 `json:"instances,omitempty"`
	Reads     []keptRead               `json:"reads,omitempty"`
	// Sessions is, by agent, the session the status the read made named:
	// whose context a command says of the others.
	Sessions map[string]string `json:"sessions,omitempty"`
	// Log is what the ledger answered the read of each agent: a command
	// planning from the world reads it in place of the ledger's lines.
	Log *KeptLog `json:"log,omitempty"`
	// Index is the fleet's ledger index in the process that read, where it
	// had one: a command in a process of its own starts its index from it
	// (ReadKept), and asks the ledger only past it, whether or not it plans
	// from the rest of the world.
	Index *ledger.IndexState `json:"index,omitempty"`
}

// keptRead is a session read as a snapshot keeps it: its error as words.
type keptRead struct {
	spec.SessionRead
	Err string `json:"err,omitempty"`
}

// Snapshot is what c's last Read observed, at at, with the ledger as mark
// found it; ok is false where the read or the mark left something unread
// (NotWhole says what), which no command takes from a snapshot.
func (c *Crew) Snapshot(at time.Time, mark plan.Mark) (Snapshot, bool) {
	if c.NotWhole(mark) != "" {
		return Snapshot{}, false
	}
	w := c.World
	lines, bad, _ := mark.Lines()
	s := Snapshot{At: at.UTC(), Lines: lines, Bad: bad, Observed: w.Observed, Fleet: w.Fleet, Boot: w.Boot, Unbooted: w.BootUnread}
	s.Sessions = c.Sessions()
	if c.log != nil {
		s.Log = keepLog(c.log, c.Agents)
	}
	if x, ok := ledger.IndexOf(c.Dirs, c.Roster.Project).State(); ok {
		s.Index = &x
	}
	roster := map[string]bool{}
	for _, a := range c.Roster.Agents {
		roster[a.Name] = true
	}
	for _, a := range c.Agents {
		if !roster[a.Name] {
			s.Instances = append(s.Instances, a.Name)
		}
	}
	for _, r := range c.Reads {
		k := keptRead{SessionRead: r}
		if r.Err != nil {
			k.SessionRead.Err, k.Err = nil, r.Err.Error()
		}
		s.Reads = append(s.Reads, k)
	}
	return s, true
}

// NotWhole is what c's last Read, or the ledger as mark found it, left
// unread, the first of them; "" where the read was whole.
func (c *Crew) NotWhole(mark plan.Mark) string {
	w := c.World
	_, _, read := mark.Lines()
	for _, why := range []struct {
		is   bool
		what string
	}{
		{!read, "the ledger was not read"},
		{w.Unread != "", w.Unread},
		{w.NoList != "", "the runtime's session list: " + w.NoList},
		{w.NoLedger != "", "the ledger: " + w.NoLedger},
		{w.LedgerLater, "the ledger waits for the Engine to start"},
		{w.Fleet.Unread != "", "the fleet's sessions: " + w.Fleet.Unread},
		{w.Fleet.MachineUnread != "", "the machine's sessions: " + w.Fleet.MachineUnread},
		{w.Fleet.Reserved != 0, "a start admitted this round is not yet settled"},
		{c.listed.Partial != "", c.listed.Partial},
	} {
		if why.is {
			return why.what
		}
	}
	return ""
}

// ReadFrom is Read with what costs most taken from s, at now: the
// roster's agents, their stops and the agents' own are read again, and the
// ledger's marks are made from what it answered s's read (s.Log). It is
// false, and the crew is to be read live, where s is older than young or
// from later than now, where the ledger moved since s, by read, where s
// kept no answer of the ledger for an agent read now, or where an instance
// s names is not one now.
func (c *Crew) ReadFrom(ctx context.Context, h Host, s Snapshot, now time.Time, young time.Duration, read plan.Ledger) bool {
	if age := now.Sub(s.At); age < 0 || age > young || s.Log == nil || plan.MovedSince(read, s.Lines, s.Bad) {
		return false
	}
	h = keptHost{h, s.Log}
	defer c.readNotesOnce()()
	w, _ := c.begin(ctx, h)
	for _, name := range s.Instances {
		in, ok := h.Instance(name)
		if !ok {
			return false
		}
		c.Agents = append(c.Agents, in)
	}
	if !s.Log.answers(c.Agents) {
		return false
	}
	w.Observed = make(map[string]plan.Observed, len(s.Observed))
	for name, o := range s.Observed {
		if o.Session != "" {
			o.InHome = c.InHome(name, o.Session)
			o.BoundSize = h.Size(o.Home, o.Session)
		}
		o.Holding = slices.Clone(o.Holding)
		w.Observed[name] = o
	}
	w.Fleet = s.Fleet
	w.Fleet.ByTeam, w.Fleet.ByKind, w.Fleet.MachineBy = counts(s.Fleet.ByTeam), counts(s.Fleet.ByKind), counts(s.Fleet.MachineBy)
	w.Boot, w.BootUnread = s.Boot, s.Unbooted
	c.Reads = nil
	for _, k := range s.Reads {
		r := k.SessionRead
		if k.Err != "" {
			r.Err = errors.New(k.Err)
		}
		c.Reads = append(c.Reads, r)
	}
	c.listed = Listing{}
	for name, session := range s.Sessions {
		c.listed.Agents = append(c.listed.Agents, Seen{Name: name, Session: session})
	}
	c.finish(ctx, &w, h)
	c.World.Context = h.LastContext
	return true
}

// seedIndex starts this process's index of the fleet's ledger from the
// one s kept, where it has read nothing: its readers then ask only for the
// lines past s's, however old s is, since the first read finds s's line
// again or reads the chain whole (ledger.Index.Seed).
func (c *Crew) seedIndex(s Snapshot) {
	if s.Index != nil {
		ledger.IndexOf(c.Dirs, c.Roster.Project).Seed(*s.Index)
	}
}

// SeedIndex is seedIndex from world, a kept world as the Engine's reading
// hands it on: status, which plans nothing from the world, still takes its
// index of the ledger from it. A world that does not decode, or keeps no
// index, seeds nothing, and the ledger is read as before.
func SeedIndex(d paths.Dirs, project string, world json.RawMessage) {
	if s := indexIn(world); s != nil {
		ledger.IndexOf(d, project).Seed(*s)
	}
}

// indexIn is the index of the ledger that world, a kept world, keeps; nil
// where it does not decode or keeps none.
func indexIn(world json.RawMessage) *ledger.IndexState {
	var s struct {
		Index *ledger.IndexState `json:"index"`
	}
	if len(world) == 0 || json.Unmarshal(world, &s) != nil {
		return nil
	}
	return s.Index
}

// HoldsIn is observe.Holds as world, a kept world, had it: from the index of
// the ledger it keeps, asking the Engine nothing and leaving this process's
// own index where it is. false where world keeps none.
func HoldsIn(world json.RawMessage) (holding func(agent string) (string, bool), ok bool) {
	s := indexIn(world)
	if s == nil {
		return nil, false
	}
	x := new(ledger.Index)
	return x.Holding, x.Seed(*s)
}

// SeedFromKept starts this process's index of project's ledger from the
// world the Engine's worker kept last (Index.Seed), asked only where the
// index has read nothing: a command's first read, never a round of a worker
// whose index is warm.
func SeedFromKept(ctx context.Context, d paths.Dirs, project string) {
	x := ledger.IndexOf(d, project)
	if !x.ReadNone() {
		return
	}
	if s, err := sendWorld(ctx, d, project); err == nil && s.Index != nil {
		x.Seed(*s.Index)
	}
}

// KeptYoung is how old a world a watch kept may be for a command to plan
// from it: a round runs every few seconds.
const KeptYoung = 15 * time.Second

// ReadKept is Read for send and start: what costs most is taken from the
// world the fleet's watch last kept (ReadFrom) while it is no older than
// KeptYoung, or KeptStill where the Engine's agent rows vouch for it
// (keptReach), and the ledger has not moved since, and its age is the line
// it returns; otherwise everything is read live, and it returns none. A
// kept world is one read whole, so it only ever makes a state older, never
// idle (R5). A start's launch reads again live, whichever this was: who
// holds its session and the project's room (R4). past is the ledger as that
// is asked of it, once this process's index is seeded from the kept world.
func (c *Crew) ReadKept(ctx context.Context, h Host, past plan.Ledger) []string {
	if s, err := c.sendWorld(ctx); err == nil {
		c.seedIndex(s)
		now := c.Now()
		reach, vouched := c.keptReach(ctx, s, now)
		if c.ReadFrom(ctx, h, s, now, reach, past) {
			line := "what runs, as the Engine's worker read it " + now.Sub(s.At).Round(100*time.Millisecond).String() + " ago"
			if vouched {
				line += ", no agent moved since"
			}
			return []string{line}
		}
	}
	c.Read(ctx, h)
	return nil
}

// Sessions is, by agent, the session the last read's status named:
// whose transcripts are the others' when one agent's context is read.
func (c *Crew) Sessions() map[string]string {
	out := make(map[string]string, len(c.listed.Agents))
	for _, a := range c.listed.Agents {
		out[a.Name] = a.Session
	}
	return out
}

// counts is m, a fleet's count, as its own map: never nil.
func counts(m map[string]int) map[string]int {
	if m == nil {
		return map[string]int{}
	}
	return maps.Clone(m)
}

// observed is the name a watch's round keeps its world under, in the
// fleet's folder of skein's cache (facts/derived).
const observed = "observed.json"

// keepWorld keeps the world c's watch round just read, the ledger as c.Mark
// found it before the read, where the read left nothing unread; otherwise
// it drops what an earlier round kept, so no command plans from a read
// older than one that could not be made. A world not kept is read live by
// the next command (R5); one the cache would not drop is refused by its
// age a few seconds on, as ReadFrom's young.
func (c *Crew) keepWorld() {
	m, err := spec.WiredMeasures(c.Dirs.Cache)
	if err != nil {
		return
	}
	project := c.Roster.Project
	if s, ok := c.Snapshot(c.ReadAt, c.Mark); ok && m.KeepMeasure(project, observed, s) == nil {
		return
	}
	_ = m.DropMeasure(project, observed) //nolint:errcheck // a world the cache keeps is refused by its age, as above
}

// readingWithin bounds sendWorld's ask of the Engine: a send never waits on it.
const readingWithin = 2 * time.Second

// sendWorld is the world in the reading c was given, taken once, else
// sendWorld's.
func (c *Crew) sendWorld(ctx context.Context) (Snapshot, error) {
	if got := c.Given; got != nil {
		c.Given = nil
		if s, ok := worldIn(*got); ok {
			return s, nil
		}
	}
	return sendWorld(ctx, c.Dirs, c.Roster.Project)
}

// worldIn is the world got keeps: false for none, one a Command outdated, and
// one that does not decode.
func worldIn(got spec.EngineReading) (s Snapshot, ok bool) {
	ok = !got.None && !got.Stale && len(got.World) > 0 && json.Unmarshal(got.World, &s) == nil
	return s, ok // after the decode: Go leaves open whether one return reads s before it
}

// sendWorld is the world a send plans from: the Engine's reading's, where the
// Engine holds one not stale, else Kept's.
func sendWorld(ctx context.Context, d paths.Dirs, project string) (Snapshot, error) {
	if r, err := spec.WiredReadings(d.State); err == nil {
		ctx, cancel := context.WithTimeout(ctx, readingWithin)
		got, err := r.Reading(ctx, project)
		cancel()
		if s, ok := worldIn(got); err == nil && ok {
			return s, nil
		}
	}
	return Kept(d, project)
}

// Kept is the world project's watch last kept in d's cache folder; one never
// kept, or dropped, is fs.ErrNotExist.
func Kept(d paths.Dirs, project string) (Snapshot, error) {
	var s Snapshot
	m, err := spec.WiredMeasures(d.Cache)
	if err == nil {
		err = m.ReadMeasure(project, observed, &s)
	}
	return s, err
}
