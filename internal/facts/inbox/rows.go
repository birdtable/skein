package inbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// rowsWait is how long one call of Rows waits on the Engine before its
// error is returned: a hook's whole budget is a few seconds (R9). A
// command's Post waits spec.EngineWriteWait (Rows.Hook).
const rowsWait = 2 * time.Second

// Rows is the Store that keeps an agent's notes in its fleet's inbox table
// (spec.InboxRows), held by the Host of Machine. On disk it keeps only the
// agent's wake file, which it appends a line to as a note is held or the
// hook nudged: a counter by its size, holding no note, which the hook
// watches. A mark is a note's seq.
type Rows struct {
	// Open is project's inbox table for the state folder state.
	Open func(state, project string) (spec.InboxRows, error)
	// Machine is this machine's name.
	Machine func() string
	// Now is the time a hand is marked at.
	Now func() time.Time
	// Hook is whether the program answers a hook, whose Post waits
	// rowsWait, inside the hook's budget (R9). A command's Post is a write
	// through the Engine, which may make the fleet's database first, so it
	// waits spec.EngineWriteWait.
	Hook bool
}

var _ Store = Rows{}

// Watched is Store's: the agent's wake file.
func (Rows) Watched(d paths.Dirs, project, agent string) (string, error) {
	return wakePath(d, project, agent)
}

// call runs fn on project's inbox, under rowsWait.
func (r Rows) call(d paths.Dirs, project string, fn func(ctx context.Context, in spec.InboxRows) error) error {
	return r.within(rowsWait, d, project, fn)
}

// within runs fn on project's inbox, under wait.
func (r Rows) within(wait time.Duration, d paths.Dirs, project string, fn func(ctx context.Context, in spec.InboxRows) error) error {
	in, err := r.Open(d.State, project)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; the inbox's callers hand in no context
	defer cancel()
	return fn(ctx, in)
}

// Post is Store's: n held in the table, then the wake file written.
func (r Rows) Post(d paths.Dirs, project, agent string, n Note) error {
	held := spec.HeldNote{Project: project, Machine: r.Machine(), Agent: agent, InboxNote: n.Spec(), Quiet: n.Quiet, Seen: n.Seen, Hold: n.Hold,
		Decides: n.Decides, Opinion: n.Opinion}
	wait := spec.EngineWriteWait
	if r.Hook {
		wait = rowsWait
	}
	if err := r.within(wait, d, project, func(ctx context.Context, in spec.InboxRows) error { return in.HoldNote(ctx, held) }); err != nil {
		return err
	}
	return wake(d, project, agent)
}

// rows are the agent's notes as the table holds them, by seq.
func (r Rows) rows(d paths.Dirs, project, agent string) (out []spec.HeldNote, err error) {
	err = r.call(d, project, func(ctx context.Context, in spec.InboxRows) error {
		out, err = in.HeldNotes(ctx, project, r.Machine(), agent)
		return err
	})
	return out, err
}

// PendingWithin is Pending, held at the Engine up to wait for the agent's
// inbox to empty: the notes that still wait when it answers.
func (r Rows) PendingWithin(d paths.Dirs, project, agent string, wait time.Duration) (int, error) {
	var got []spec.HeldNote
	err := r.within(wait+rowsWait, d, project, func(ctx context.Context, in spec.InboxRows) (err error) {
		if w, ok := in.(spec.InboxWaiter); ok {
			got, err = w.HeldNotesWithin(ctx, project, r.Machine(), agent, wait)
		} else {
			got, err = in.HeldNotes(ctx, project, r.Machine(), agent)
		}
		return err
	})
	n := 0
	for _, h := range got {
		if !h.Quiet {
			n++
		}
	}
	return n, err
}

// NoteWithin is one read held at the Engine up to wait, until the agent has
// a note that wakes it past the mark after or its inbox is nudged: the mark
// of the last note it answered, after where it answered none.
// spec.ErrNoNoteWait where the table's rows hold no such read.
func (r Rows) NoteWithin(ctx context.Context, d paths.Dirs, project, agent string, after int, wait time.Duration) (int, error) {
	in, err := r.Open(d.State, project)
	if err != nil {
		return after, err
	}
	w, ok := in.(spec.InboxNoteWaiter)
	if !ok {
		return after, spec.ErrNoNoteWait
	}
	got, err := w.NoteWithin(ctx, project, r.Machine(), agent, int64(after), wait)
	for _, h := range got {
		after = max(after, int(h.Seq))
	}
	return after, err
}

// Held is Store's: the notes past seq past, a note handed out and not
// taken Redelivered, and the last note's seq, past where none is later.
func (r Rows) Held(d paths.Dirs, project, agent string, past int) ([]Note, int, error) {
	got, err := r.rows(d, project, agent)
	if err != nil {
		return nil, 0, err
	}
	var out []Note
	mark := past
	for _, h := range got {
		if int(h.Seq) <= past {
			continue
		}
		mark = int(h.Seq)
		out = append(out, Note{ID: h.ID, At: h.At, From: h.From, Text: h.Text, Quiet: h.Quiet, Ticket: h.Ticket, Seen: h.Seen, Hold: h.Hold,
			Redelivered: !h.Handed.IsZero()})
	}
	return out, mark, nil
}

var _ Lister = Rows{}

// HeldAll is Lister's: every agent's held notes of project in one call,
// ErrNoList where the table's rows read one agent's a call.
func (r Rows) HeldAll(d paths.Dirs, project string) (map[string][]Marked, error) {
	var got []spec.HeldNote
	err := r.call(d, project, func(ctx context.Context, in spec.InboxRows) (err error) {
		l, ok := in.(spec.InboxFleetRows)
		if !ok {
			return ErrNoList
		}
		got, err = l.FleetHeldNotes(ctx, project, r.Machine())
		return err
	})
	if errors.Is(err, spec.ErrNoFleetNotes) {
		err = ErrNoList
	}
	if err != nil {
		return nil, err
	}
	out := map[string][]Marked{}
	for _, h := range got {
		out[h.Agent] = append(out[h.Agent], Marked{Mark: int(h.Seq), ID: h.ID, At: h.At, From: h.From, Text: h.Text, Quiet: h.Quiet,
			Ticket: h.Ticket, Seen: h.Seen, Hold: h.Hold, Redelivered: !h.Handed.IsZero()})
	}
	return out, nil
}

// upTo is the ids of the agent's notes up to seq mark that keep says to.
func (r Rows) upTo(d paths.Dirs, project, agent string, mark int, keep func(spec.HeldNote) bool) ([]string, error) {
	got, err := r.rows(d, project, agent)
	var ids []string
	for _, h := range got {
		if int(h.Seq) <= mark && keep(h) {
			ids = append(ids, h.ID)
		}
	}
	return ids, err
}

// Handed is Store's: the notes up to mark not handed out before, marked.
func (r Rows) Handed(d paths.Dirs, project, agent string, mark int) error {
	ids, err := r.upTo(d, project, agent, mark, func(h spec.HeldNote) bool { return h.Handed.IsZero() })
	if err != nil || len(ids) == 0 {
		return err
	}
	return r.call(d, project, func(ctx context.Context, in spec.InboxRows) error {
		return in.HandNotes(ctx, project, r.Machine(), agent, ids, r.Now())
	})
}

// TakeTo is Store's: the notes up to mark marked taken, their rows kept.
func (r Rows) TakeTo(d paths.Dirs, project, agent string, mark int) error {
	ids, err := r.upTo(d, project, agent, mark, func(spec.HeldNote) bool { return true })
	if err != nil || len(ids) == 0 {
		return err
	}
	return r.call(d, project, func(ctx context.Context, in spec.InboxRows) error {
		return in.DropNotes(ctx, project, r.Machine(), agent, spec.LetGo{IDs: ids, At: r.Now()})
	})
}

// Drop is Store's: the note id marked dropped for why, its row kept. The
// caller's ledger line says it too.
func (r Rows) Drop(d paths.Dirs, project, agent, id, why string, at time.Time) error {
	return r.call(d, project, func(ctx context.Context, in spec.InboxRows) error {
		if at.IsZero() {
			at = r.Now()
		}
		return in.DropNotes(ctx, project, r.Machine(), agent, spec.LetGo{IDs: []string{id}, At: at, Why: why})
	})
}

// Nudge is Store's: the wake file written, and the read the agent's wait at
// a stop holds at the Engine answered.
func (r Rows) Nudge(d paths.Dirs, project, agent string) error {
	if err := wake(d, project, agent); err != nil {
		return err
	}
	if r.Open == nil {
		return nil
	}
	_ = r.call(d, project, func(ctx context.Context, in spec.InboxRows) error { //nolint:errcheck // the wake file is the nudge; the wait looks at it too, later
		if w, ok := in.(spec.InboxNoteWaiter); ok {
			return w.NudgeNotes(ctx, project, r.Machine(), agent, r.Now())
		}
		return nil
	})
	return nil
}

// Kick is Store's: a Nudge.
func (r Rows) Kick(d paths.Dirs, project, agent string, _ time.Time) error {
	return r.Nudge(d, project, agent)
}

// wakePath is the agent's wake file: <state>/<project>/agents/<agent>/wake.
func wakePath(d paths.Dirs, project, agent string) (string, error) {
	dir, err := folder(d, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "wake"), nil
}

// wake appends a line to the agent's wake file, 0600 in a 0700 folder, so
// its FileChanged hook fires. It appends, and never replaces the file, so
// the file the hook watches is the one written.
func wake(d paths.Dirs, project, agent string) error {
	path, err := wakePath(d, project, agent)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return appendLine(path, []byte("."))
}
