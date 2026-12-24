// Package factfeed is the record as its feeders' store, the index's
// Feeder over spec.FactRows: Resume is where a fleet's record stopped
// reading a file, Note queues what a feeder read since, with no I/O, and
// Flush puts the queue, each fleet's notes in as few puts as fit a call.
//
// A file is its session's fleet's: the caller's Resolve names the fleet
// and the agent of a session, a subagent's by its parent. A file of a
// session in no fleet is not stored. A session not known yet stores
// nothing and no checkpoint: its feeder is told it was refused, and reads
// the file again from its start once it is known.
//
// A note moves its file from where the record holds it, never from where a
// Resume once read it, so a note the record refuses, one from past there,
// is Refused once, and its feeder reads the file again from Resume;
// refused again there, it is left there and not told again.
//
// A put that got no answer in time may still be being written: its files'
// notes wait, merged with what is read after, for PutHold before they are
// sent again, so a record that is slow is not sent the same notes each
// round.
package factfeed

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Resolve is the fleet and agent of session, known false while nothing
// names it yet; a known session of no fleet has project "".
type Resolve func(session string) (project, agent string, known bool)

// Options are a Feeder's: its record, the fleets it reads, how its sessions
// are resolved, how its parser goes on from a file's rows, and the machine
// its sweeps walk. After is how long a note waits for a Flush its owner
// does not make, and Cap the most a put carries; Warn is told when such a
// flush fails, nil for no one: its notes wait for the next.
type Options struct {
	Rows    spec.FactRows
	Fleets  func() []string
	Resolve Resolve
	Read    spec.FactRead
	Machine string
	After   time.Duration // FlushAfter when zero
	Cap     int64         // PutCap when zero
	FlushAt int           // FlushFacts when zero
	Warn    func(error)
	Now     func() time.Time // time.Now when nil
}

// FlushAfter is how long a note waits for its put, and PutCap the most of
// its notes one put carries, under the socket's bound on a call. FlushFacts
// is how many facts may wait before a flush starts at once, not after
// FlushAfter, and Behind how many times that the reader waits on a flush:
// a first read of a large fleet otherwise holds every fact it has read
// until the timer, and each put's whole body as it is written.
const (
	FlushAfter = 500 * time.Millisecond
	PutCap     = 4 << 20
	FlushFacts = 8192
	Behind     = 4
)

// PutHold is how long the notes of a put that got no answer in time wait
// before they are sent again.
const PutHold = 30 * time.Second

// A Feeder is the record as the view's transcript cache stores it:
// spec.TranscriptStore, and the sweeps of its walks.
type Feeder struct {
	o      Options
	ctx    context.Context // the owner's, for the flushes no owner makes
	flush  sync.Mutex      // one Flush at a time
	mu     sync.Mutex
	notes  map[key]*note
	sweeps []spec.FactSweep
	timer  *time.Timer
	closed bool
	// queued is how many facts were noted since the last take, and now that
	// the timer was set to flush at once. A note a flush sent back (held, or
	// its put failed) is not counted: it waits for the timer, or a take spins
	// on it
	queued int
	now    bool
	// fleet is the fleet each file is stored in, once its session is known
	fleet map[key]string
	// refused is where the record held each file when a note of it was
	// last refused, and told the files whose feeder Refused has not yet
	// said so
	refused map[key]int64
	told    map[key]bool
	// sent is when each file of a put that got no answer in time may be
	// sent again
	sent map[key]time.Time
}

var _ spec.TranscriptStore = (*Feeder)(nil)

type key struct {
	machine  string
	dev, ino uint64
}

func keyOf(id transcriptfact.FileID) key { return key{id.Machine, id.Dev, id.Ino} }

// own is id read on f's machine where it names none: a parser names the
// file, the feeder the machine that read it.
func (f *Feeder) own(id transcriptfact.FileID) transcriptfact.FileID {
	if id.Machine == "" {
		id.Machine = f.o.Machine
	}
	return id
}

type note struct {
	id       transcriptfact.FileID
	path     string
	from, to int64
	state    []byte
	facts    transcriptfact.Facts
	// since is when the file was first noted with nothing of it waiting
	since time.Time
}

// New is a Feeder of o, whose flushes no owner makes run under ctx's values
// and outlive its end.
func New(ctx context.Context, o Options) *Feeder {
	o.After, o.Cap, o.FlushAt = cmp.Or(o.After, FlushAfter), cmp.Or(o.Cap, PutCap), cmp.Or(o.FlushAt, FlushFacts)
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Feeder{o: o, ctx: context.WithoutCancel(ctx), notes: map[key]*note{}, fleet: map[key]string{}, refused: map[key]int64{}, told: map[key]bool{},
		sent: map[key]time.Time{}}
}

// Resume is where a fleet's record stopped reading the file, the parser's
// state there and what its rows hold before it, false when no fleet holds
// state to go on from. A note still queued is nothing to go on from. A
// read that fails is its error, never nothing held.
func (f *Feeder) Resume(ctx context.Context, id transcriptfact.FileID) (transcriptfact.Held, bool, error) {
	return f.held(ctx, id, f.o.Read)
}

// Whole is whether a fleet's record holds all of the file, to its size: a
// Resume of it would read nothing on. It asks only where the file is held,
// not for its rows, so a feeder just started asks it of a file before it
// asks for a Resume.
func (f *Feeder) Whole(ctx context.Context, id transcriptfact.FileID) (bool, error) {
	held, ok, err := f.held(ctx, id, f.o.Read.WhereOnly())
	return ok && held.Offset == id.Size, err
}

// held is where a fleet's record holds the file, as read asks.
func (f *Feeder) held(ctx context.Context, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	id = f.own(id)
	k := keyOf(id)
	f.mu.Lock()
	_, queued := f.notes[k]
	known := f.fleet[k]
	f.mu.Unlock()
	if queued {
		return transcriptfact.Held{}, false, nil
	}
	fleets := f.o.Fleets()
	if known != "" {
		fleets = []string{known}
	}
	for _, fleet := range fleets {
		held, ok, err := f.o.Rows.FactsHeld(ctx, fleet, id, read)
		switch {
		case errors.Is(err, spec.ErrEngineNotOwned), errors.Is(err, spec.ErrNoFacts):
			continue // a fleet the engine does not keep, or keeps no facts of, holds no file
		case errors.Is(err, spec.ErrEngineDown):
			// A worker with no Engine has nowhere to put what it reads, so a read from the start is cost with
			// no result, and the worker restarts with the Engine: its first calls can land before the door answers.
			return transcriptfact.Held{}, false, fmt.Errorf("not read from its start, the Engine did not answer: %w", err)
		case err != nil:
			return transcriptfact.Held{}, false, err
		}
		if ok {
			f.mu.Lock()
			f.fleet[k] = fleet
			f.mu.Unlock()
			return held, true, nil
		}
	}
	return transcriptfact.Held{}, false, nil
}

// Queue is how many files' notes wait for a put, and how long the one
// that has waited longest has, at now.
func (f *Feeder) Queue(now time.Time) (int, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var longest time.Duration
	for _, n := range f.notes {
		longest = max(longest, now.Sub(n.since))
	}
	return len(f.notes), longest
}

// Waiting is the paths of the files whose notes wait for a put.
func (f *Feeder) Waiting() map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]bool, len(f.notes))
	for _, n := range f.notes {
		out[n.path] = true
	}
	return out
}

// Refusing is each file, by its device and inode, with a refused note its
// feeder has not yet been told of by Refused: a pass that gives the cache
// only the files that changed gives it these too.
func (f *Feeder) Refusing() map[[2]uint64]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[[2]uint64]bool, len(f.told))
	for k := range f.told {
		if k.machine == f.o.Machine {
			out[[2]uint64{k.dev, k.ino}] = true
		}
	}
	return out
}

// Refused is whether a note of the file was refused since Refused last said
// so: its feeder reads it again from Resume.
func (f *Feeder) Refused(id transcriptfact.FileID) bool {
	k := keyOf(f.own(id))
	f.mu.Lock()
	defer f.mu.Unlock()
	told := f.told[k]
	delete(f.told, k)
	return told
}

// Note queues what a feeder read of the file at path, from from to to: the
// facts, and the parser's state at to, nil for none. A file noted twice
// before its put is one note, from the first from, with every fact. Past
// FlushAt facts waiting a flush starts at once, and past Behind times that
// Note makes the flush itself before it returns, so a read faster than its
// puts holds a bounded number of facts, not the whole fleet's.
func (f *Feeder) Note(id transcriptfact.FileID, path string, from, to int64, state []byte, facts transcriptfact.Facts) {
	id = f.own(id)
	k := keyOf(id)
	f.mu.Lock()
	n, ok := f.notes[k]
	if !ok {
		n = &note{from: from, since: f.o.Now()}
		f.notes[k] = n
	}
	n.id, n.path, n.to, n.state = id, path, to, state
	if n.facts.Empty() {
		n.facts = n.facts.And(facts) // a copy: the caller's slices are never kept
	} else {
		n.facts.Append(facts) // the note's own slices, grown in place
	}
	f.queued += facts.Len()
	behind := f.queued >= Behind*f.o.FlushAt
	f.arm()
	f.mu.Unlock()
	if behind {
		f.flushLater()
	}
}

// Sweep queues a walk of the folders that listed them whole, seen the files
// it found, with the next put of each fleet; a later sweep of the same
// folders replaces it. A file whose note was refused and that seen does not
// hold is no longer one to read again (Refusing).
func (f *Feeder) Sweep(seen []transcriptfact.FileID, under []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweeps = slices.DeleteFunc(f.sweeps, func(s spec.FactSweep) bool { return slices.Equal(s.Under, under) })
	f.sweeps = append(f.sweeps, spec.FactSweep{Machine: f.o.Machine, Seen: seen, Under: under, At: time.Now()})
	// a refused file the listing no longer holds is read again by no one
	held := make(map[key]bool, len(seen))
	for _, id := range seen {
		held[keyOf(f.own(id))] = true
	}
	for k := range f.told {
		if !held[k] {
			delete(f.told, k)
		}
	}
	f.arm()
}

// arm starts the timer that flushes a note or a sweep no owner flushed:
// after FlushAfter, or at once where FlushAt facts wait. The caller holds
// f.mu.
func (f *Feeder) arm() {
	if f.closed || (len(f.notes) == 0 && len(f.sweeps) == 0) {
		return
	}
	full := f.queued >= f.o.FlushAt
	if f.timer != nil && full && !f.now && f.timer.Stop() {
		f.timer = nil // set again below, to fire at once
	}
	if f.timer == nil {
		after := f.o.After
		if full {
			after = 0
		}
		f.timer, f.now = time.AfterFunc(after, f.flushLater), full
	}
}

// flushLater is the flush of a note no owner flushed.
func (f *Feeder) flushLater() {
	if err := f.Flush(f.ctx); err != nil && f.o.Warn != nil {
		f.o.Warn(err)
	}
}

// Flush puts what is queued: each fleet's notes, cut to fit a put, and the
// sweeps with them. A note whose session is of no fleet is dropped, and one
// whose session is not known yet is refused. A put that fails keeps its
// notes and the sweeps for the next Flush, and is its error.
func (f *Feeder) Flush(ctx context.Context) error {
	f.flush.Lock()
	defer f.flush.Unlock()
	notes, sweeps, ok := f.take()
	if !ok {
		return nil
	}
	byFleet := map[string][]*note{}
	for _, n := range sortedNotes(notes) {
		fleet, ok := f.fleetOf(n)
		switch {
		case !ok:
			f.refuse(n, unknown) // read again from its start once its session is known
		case fleet != "":
			byFleet[fleet] = append(byFleet[fleet], n)
		}
	}
	if len(sweeps) > 0 {
		for _, fleet := range f.o.Fleets() { // a sweep is every fleet's: its files may be any's
			if _, ok := byFleet[fleet]; !ok {
				byFleet[fleet] = nil
			}
		}
	}
	var failed error
	for _, fleet := range slices.Sorted(maps.Keys(byFleet)) {
		switch err := f.put(ctx, fleet, byFleet[fleet], sweeps); {
		case errors.Is(err, spec.ErrEngineNotOwned), errors.Is(err, spec.ErrNoFacts): // stored nowhere, as a file of no fleet
		case err != nil:
			failed = cmp.Or(failed, err)
			if errors.Is(err, context.DeadlineExceeded) {
				f.hold(byFleet[fleet])
			}
			f.requeue(byFleet[fleet], nil)
		}
	}
	if failed != nil {
		f.requeue(nil, sweeps) // a fleet that took none sweeps again; another, again, changes nothing
	}
	f.mu.Lock()
	f.arm()
	f.mu.Unlock()
	return failed
}

// take is what is queued for a put, and stops the timer: the notes but
// those of a file still held (hold), which wait queued; false once f is
// closed.
func (f *Feeder) take() (map[key]*note, []spec.FactSweep, bool) {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil, nil, false
	}
	notes, sweeps := f.notes, f.sweeps
	f.notes, f.sweeps, f.queued = map[key]*note{}, nil, 0
	if f.timer != nil {
		f.timer.Stop()
		f.timer, f.now = nil, false
	}
	now := f.o.Now()
	var wait []*note
	for k, n := range notes {
		if until, ok := f.sent[k]; ok && now.Before(until) {
			wait = append(wait, n) // its last put may still be being written
			delete(notes, k)
		} else {
			delete(f.sent, k)
		}
	}
	f.mu.Unlock()
	f.requeue(wait, nil)
	return notes, sweeps, true
}

// put sends notes to fleet's record in as few puts as fit the cap, the
// sweeps with the first, and says what each refused.
func (f *Feeder) put(ctx context.Context, fleet string, notes []*note, sweeps []spec.FactSweep) error {
	puts := batches(notes, f.o.Cap)
	if len(puts) == 0 {
		puts = [][]spec.FactNote{nil} // the sweeps alone
	}
	for _, batch := range puts {
		for i := range batch {
			batch[i].Format = f.o.Read.Format
		}
		round, err := f.o.Rows.PutFacts(ctx, fleet, batch, sweeps)
		if err != nil {
			return err
		}
		sweeps = nil
		f.mu.Lock()
		for _, id := range round.Written {
			delete(f.refused, keyOf(id))
		}
		f.mu.Unlock()
		for _, r := range round.Refused {
			f.refuse(&note{id: r.ID}, r.At)
		}
	}
	return nil
}

// hold keeps notes' files from the next puts for PutHold: a put of them
// got no answer in time, and the record may still be writing it.
func (f *Feeder) hold(notes []*note) {
	until := f.o.Now().Add(PutHold)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, n := range notes {
		f.sent[keyOf(n.id)] = until
	}
}

// fleetOf is the fleet n's file is stored in, from its session, false while
// its session is not known.
func (f *Feeder) fleetOf(n *note) (string, bool) {
	k := keyOf(n.id)
	f.mu.Lock()
	fleet, held := f.fleet[k]
	f.mu.Unlock()
	if held {
		return fleet, true
	}
	session := sessionOf(n.facts)
	if session == "" {
		return "", false
	}
	project, agent, known := f.o.Resolve(session)
	if !known {
		return "", false
	}
	for i := range n.facts.Sessions {
		s := &n.facts.Sessions[i]
		if s.Kind == transcriptfact.Main && s.ID == session && s.Project == "" {
			s.Project, s.Agent = project, agent
		}
	}
	f.mu.Lock()
	f.fleet[k] = project
	f.mu.Unlock()
	return project, true
}

// sessionOf is the session a file's facts belong to: its main session, a
// subagent's parent, or the session its first prompt, call or action
// names.
func sessionOf(facts transcriptfact.Facts) string {
	for _, s := range facts.Sessions {
		if s.Kind == transcriptfact.Subagent && s.Parent != "" {
			return s.Parent
		}
		if s.Kind == transcriptfact.Main {
			return s.ID
		}
	}
	switch {
	case len(facts.Prompts) > 0:
		return facts.Prompts[0].Session
	case len(facts.Calls) > 0:
		return facts.Calls[0].Session
	case len(facts.Actions) > 0:
		return facts.Actions[0].Session
	}
	return ""
}

// unknown is where a note is refused whose session is not known yet: no
// offset, so a refusal once it is known is told again.
const unknown = -1

// refuse drops a note the record refused, held at at, and tells its feeder,
// unless it was refused there already: then the file waits there.
func (f *Feeder) refuse(n *note, at int64) {
	k := keyOf(n.id)
	f.mu.Lock()
	defer f.mu.Unlock()
	if was, ok := f.refused[k]; ok && was == at {
		return
	}
	f.refused[k], f.told[k] = at, true
}

// requeue puts back notes and sweeps no put took, under any queued since.
func (f *Feeder) requeue(notes []*note, sweeps []spec.FactSweep) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, n := range notes {
		k := keyOf(n.id)
		if later, ok := f.notes[k]; ok {
			n.to, n.state, n.facts = later.to, later.state, n.facts.And(later.facts)
		}
		f.notes[k] = n
	}
	for _, s := range sweeps {
		if !slices.ContainsFunc(f.sweeps, func(t spec.FactSweep) bool { return slices.Equal(t.Under, s.Under) }) {
			f.sweeps = append(f.sweeps, s)
		}
	}
}

// Close puts what f holds and stops its timer for good: what it could not
// put, its error, is read again by the next process.
func (f *Feeder) Close(ctx context.Context) error {
	err := f.Flush(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	return err
}

// sortedNotes is notes in the order of their files.
func sortedNotes(notes map[key]*note) []*note {
	keys := slices.SortedFunc(maps.Keys(notes), func(a, b key) int {
		return cmp.Or(cmp.Compare(a.machine, b.machine), cmp.Compare(a.dev, b.dev), cmp.Compare(a.ino, b.ino))
	})
	out := make([]*note, 0, len(keys))
	for _, k := range keys {
		out = append(out, notes[k])
	}
	return out
}

// batches is notes as puts of at most capBytes each, as their JSON weighs:
// a note heavier than the cap on its own is cut at its facts' lines, each
// part but the last with no state, so its file is not counted read past a
// part not yet put.
func batches(notes []*note, capBytes int64) [][]spec.FactNote {
	var out [][]spec.FactNote
	var cur []spec.FactNote
	var size int64
	for _, n := range notes {
		for _, part := range cutToFit(n, capBytes) {
			w := weight(part)
			if len(cur) > 0 && size+w > capBytes {
				out, cur, size = append(out, cur), nil, 0
			}
			cur, size = append(cur, part), size+w
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// marshal is how the cut weighs a note and a fact: json.Marshal, which a
// test counts the bytes of.
var marshal = json.Marshal //nolint:gochecknoglobals // a seam: a test counts what a cut marshals, which allocation under race does not measure

func noteOf(n *note) spec.FactNote {
	return spec.FactNote{ID: n.id, Path: n.path, From: n.from, To: n.to, State: n.state, Facts: n.facts}
}

func weight(n spec.FactNote) int64 {
	b, err := marshal(n)
	if err != nil {
		return 0
	}
	return int64(len(b))
}

// cutToFit is n as notes each under capBytes where its lines allow. Each
// fact is weighed once, by its line, and the lines are cut where the next
// would take a part past the cap, all in one pass: a note weighed and cut
// in halves again and again marshals its facts once a level, which made a
// first read of a large transcript cost a hundred times its size. Each part
// but the last has no state, so the file is not counted read past a part
// not yet put. A part the weights still leave over the cap (a line heavier
// than the cap alone, or an estimate short of what the part marshals to) is
// halved as before.
func cutToFit(n *note, capBytes int64) []spec.FactNote {
	whole := noteOf(n)
	if weight(whole) <= capBytes {
		return []spec.FactNote{whole}
	}
	return cutAtLines(n, capBytes)
}

// cutAtLines is n, which weighs over capBytes, cut at its facts' lines into
// parts each under capBytes by the lines' weights.
func cutAtLines(n *note, capBytes int64) []spec.FactNote {
	room := capBytes - weight(spec.FactNote{ID: n.id, Path: n.path, From: n.from, To: n.to, State: n.state})
	byLine := map[int64]int64{}
	n.facts.EachLine(func(line int64, fact any) {
		if line > n.from && line < n.to {
			byLine[line] += factWeight(fact)
		} else {
			byLine[n.from] += factWeight(fact)
		}
	})
	lines := slices.Sorted(maps.Keys(byLine))
	var marks []int64
	var size int64
	for _, l := range lines {
		if w := byLine[l]; size > 0 && size+w > room && l > n.from {
			marks, size = append(marks, l), 0
		}
		size += byLine[l]
	}
	if len(marks) == 0 {
		return halve(n, capBytes)
	}
	parts := n.facts.CutAll(marks)
	var out []spec.FactNote
	from := n.from
	for i, facts := range parts {
		to, state := n.to, n.state
		if i < len(marks) {
			to, state = marks[i], nil
		}
		part := &note{id: n.id, path: n.path, from: from, to: to, state: state, facts: facts}
		if p := noteOf(part); weight(p) <= capBytes {
			out = append(out, p)
		} else {
			out = append(out, halve(part, capBytes)...)
		}
		from = to
	}
	return out
}

// factWeight is a fact's JSON, and its comma, as a note's facts carry it.
func factWeight(fact any) int64 {
	b, err := marshal(fact)
	if err != nil {
		return 0
	}
	return int64(len(b)) + 1
}

// halve is n cut in half at a fact's line until each part fits or holds one
// line: what is left when the lines' weights do not cut n under the cap.
func halve(n *note, capBytes int64) []spec.FactNote {
	whole := noteOf(n)
	if weight(whole) <= capBytes {
		return []spec.FactNote{whole}
	}
	var lines []int64
	for _, l := range n.facts.Lines() {
		if l > n.from && l < n.to {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return []spec.FactNote{whole} // one line: the put says if it is too large
	}
	slices.Sort(lines)
	m := lines[len(lines)/2]
	before, after := n.facts.Cut(m)
	after.Sessions = nil // the first part carries them
	first := &note{id: n.id, path: n.path, from: n.from, to: m, facts: before}
	rest := &note{id: n.id, path: n.path, from: m, to: n.to, state: n.state, facts: after}
	return append(halve(first, capBytes), halve(rest, capBytes)...)
}
