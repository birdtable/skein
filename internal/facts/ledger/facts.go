package ledger

// The ledger's facts for the index: each line a
// skein_actions row, and a dispatch's ticket a work row on the session it
// went to. The reader goes on from the index's offset and its own small
// state, so a process reads only the lines written since the last one.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"time"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/lines"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/redact"
)

// A Store keeps what the reader read between processes: the index's
// Feeder, as the transcripts' is.
type Store interface {
	Resume(ctx context.Context, id fact.FileID) (fact.Held, bool, error)
	Note(id fact.FileID, path string, from, to int64, state []byte, f fact.Facts)
}

// StateVersion is the reader's state's shape. The index stamps every
// checkpoint with the transcript parser's format, so the state carries
// its own: another is read again from the log's start, which writes
// nothing twice.
const StateVersion = 2

// MaxAgents is how many agents the state remembers, the least recently
// seen let go first: a few roster's worth, and far under StateMax.
const MaxAgents = 512

// agentAt is what the reader keeps of one agent between lines: the
// session it runs, and a ticket sent while it was down, for its next
// start.
type agentAt struct {
	Project string    `json:"p"`
	Agent   string    `json:"a"`
	Session string    `json:"s,omitempty"` // "" while it is down
	Pending string    `json:"t,omitempty"`
	At      time.Time `json:"at"`
}

type ledgerState struct {
	V      int       `json:"v"`
	Agents []agentAt `json:"agents"`
}

// A Reader turns ledger lines into facts.
type Reader struct {
	agents map[[2]string]*agentAt
	out    fact.Facts
}

// NewReader is a reader at the log's start.
func NewReader() *Reader { return &Reader{agents: map[[2]string]*agentAt{}} }

// ResumeReader is a reader that goes on from state, or an error when the
// state is not this version's.
func ResumeReader(state []byte) (*Reader, error) {
	var s ledgerState
	if err := json.Unmarshal(state, &s); err != nil {
		return nil, err
	}
	if s.V != StateVersion {
		return nil, errors.New("a ledger state of another version")
	}
	r := NewReader()
	for i := range s.Agents {
		a := s.Agents[i]
		r.agents[[2]string{a.Project, a.Agent}] = &a
	}
	return r, nil
}

// State is what NewReader's successor needs to go on.
func (r *Reader) State() ([]byte, error) {
	s := ledgerState{V: StateVersion, Agents: make([]agentAt, 0, len(r.agents))}
	for _, a := range r.agents {
		s.Agents = append(s.Agents, *a)
	}
	sort.Slice(s.Agents, func(i, j int) bool {
		if s.Agents[i].Project != s.Agents[j].Project {
			return s.Agents[i].Project < s.Agents[j].Project
		}
		return s.Agents[i].Agent < s.Agents[j].Agent
	})
	b, err := json.Marshal(s)
	if err == nil && len(b) > fact.StateMax {
		return nil, fact.ErrState
	}
	return b, err
}

// Facts is what the lines read so far said, since the last call.
func (r *Reader) Facts() fact.Facts {
	f := r.out
	r.out = fact.Facts{}
	return f
}

// Line takes one line of the log, b without its newline, at offset off.
// A line that does not parse, or is of another schema, says nothing.
func (r *Reader) Line(b []byte, off int64) {
	var l Line
	if json.Unmarshal(b, &l) != nil || !Readable(l.Schema) || l.Action == "" || l.At.IsZero() {
		return
	}
	r.out.SkeinActions = append(r.out.SkeinActions, fact.SkeinAction{Project: l.Project, Agent: l.Agent, Action: l.Action,
		Reason: redact.Shapes().String(l.Reason), By: l.By, Config: l.Config, Exit: l.Exit, At: l.At, Offset: off})
	if t := l.Take; l.Action == JobTaken && t != nil && !t.Start.IsZero() && !t.End.Before(t.Start) {
		r.out.JobTakes = append(r.out.JobTakes, fact.JobTake{Project: l.Project, By: l.By, Job: t.Job,
			Command: redact.Shapes().String(t.Command), StartedAt: t.Start, EndedAt: t.End, WaitedS: t.WaitedS, Offset: off})
	}
	if l.Agent == "" {
		return
	}
	a := r.agent(l.Project, l.Agent, l.At)
	work := func(ticket string) {
		r.out.Work = append(r.out.Work, fact.Work{Session: a.Session, How: fact.Dispatch, Ticket: ticket, At: l.At, Offset: off})
	}
	switch l.Action {
	case Started, Resumed:
		if l.Session == "" {
			return // a line from before the ledger named sessions: nothing to attribute to
		}
		a.Session = l.Session
		// the session is this agent's: what a NOW line's work is put on
		r.out.Sessions = append(r.out.Sessions, fact.Session{ID: l.Session, Kind: fact.Main, Project: l.Project, Agent: l.Agent, StartedAt: l.At})
		if t := first(l.Ticket, a.Pending); t != "" {
			work(t)
		}
		a.Pending = ""
	case Sent:
		switch {
		case l.Ticket == "":
		case a.Session != "":
			work(l.Ticket) // to the session it runs: the note is its next prompt
		default:
			a.Pending = l.Ticket // to the session its next start runs
		}
	case Dropped:
		if l.Ticket != "" && a.Pending == l.Ticket {
			a.Pending = "" // the note that would have made the next start its work is gone
		}
	case Closed, Parked:
		a.Session = ""
	case Refused, Blocked, Expired:
		if a.Pending != "" {
			r.out.Outcomes = append(r.out.Outcomes, fact.Outcome{Ticket: a.Pending, Kind: fact.Refused, At: l.At, Offset: off})
			a.Pending = ""
		}
	}
}

// agent is the reader's memory of one agent, made if new, and the least
// recently seen let go past MaxAgents.
func (r *Reader) agent(project, agent string, at time.Time) *agentAt {
	k := [2]string{project, agent}
	a, ok := r.agents[k]
	if !ok {
		a = &agentAt{Project: project, Agent: agent}
		r.agents[k] = a
		for len(r.agents) > MaxAgents {
			var oldest [2]string
			var when time.Time
			for k2, b := range r.agents {
				if k2 != k && (when.IsZero() || b.At.Before(when)) {
					oldest, when = k2, b.At
				}
			}
			delete(r.agents, oldest)
		}
	}
	if at.After(a.At) {
		a.At = at
	}
	return a
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Feed notes in store what project's new lines in the wired Book say.
func Feed(ctx context.Context, store Store, d paths.Dirs, project string) error {
	b, err := book()
	if err != nil {
		return err
	}
	return b.Feed(ctx, store, d, project)
}

// Feed reads the log on from where store holds it, and notes what its new
// whole lines say, every fleet's: the file is one for them all. A log not
// there is nothing to read; a torn last line waits for its newline.
func (File) Feed(ctx context.Context, store Store, d paths.Dirs, _ string) error {
	path, err := Path(d)
	if err != nil {
		return err
	}
	f, err := os.Open(path) //nolint:gosec // skein's own state file
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	k, err := fileid.Of(f)
	if err != nil {
		return err
	}
	id, err := fact.Identify(k.Dev, k.Ino, f, st.Size())
	if err != nil {
		return err
	}
	id.Kind = fact.SourceRuns
	r, from := NewReader(), int64(0)
	h, ok, err := store.Resume(ctx, id)
	if err != nil {
		return err // the index could not be read: nothing is read again from 0
	}
	if ok && h.Offset <= st.Size() {
		if q, err := ResumeReader(h.State); err == nil {
			r, from = q, h.Offset
		}
	}
	if from == st.Size() {
		return nil
	}
	return note(store, id, path, r, io.NewSectionReader(f, from, st.Size()-from), from)
}

// note has r read src, which starts at offset from of the source id, and
// notes in store what its whole lines said.
func note(store Store, id fact.FileID, path string, r *Reader, src io.Reader, from int64) error {
	to, err := read(r, src, from)
	if err != nil {
		return err
	}
	if to == from {
		return nil
	}
	state, err := r.State()
	if err != nil {
		return err
	}
	store.Note(id, path, from, to, state, r.Facts())
	return nil
}

// read hands r each whole line of src, which starts at offset from, and
// is the offset past the last one: lines.From's rule. A line past
// MaxLine is passed over.
func read(r *Reader, src io.Reader, from int64) (int64, error) {
	next, _, err := lines.From(src, from, MaxLine, r.Line)
	return next, err
}
