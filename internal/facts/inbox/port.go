package inbox

import (
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Port is the inbox as the spec.Inbox port: standdown and app/lifecycle
// reach it there and import no facts/inbox (7.7 rule 4).
type Port struct{}

var (
	_ spec.Inbox       = Port{}
	_ spec.InboxLister = Port{}
	_ spec.InboxNudger = Port{}
)

// Post is Post under the state folder state, with the note's five fields.
func (Port) Post(state, project, agent string, n spec.InboxNote) error {
	return Post(paths.Dirs{State: state}, project, agent, Note{ID: n.ID, At: n.At, From: n.From, Text: n.Text, Ticket: n.Ticket})
}

// Pending is Pending under the state folder state.
func (Port) Pending(state, project, agent string) (int, error) {
	return Pending(paths.Dirs{State: state}, project, agent)
}

// Nudge is Nudge under the state folder state.
func (Port) Nudge(state, project, agent string) error {
	return Nudge(paths.Dirs{State: state}, project, agent)
}

// Waiting is Held under the state folder state without the quiet notes, as
// the port's notes.
func (Port) Waiting(state, project, agent string) ([]spec.InboxNote, error) {
	notes, _, err := Held(paths.Dirs{State: state}, project, agent)
	if err != nil {
		return nil, err
	}
	out := make([]spec.InboxNote, 0, len(notes))
	for _, n := range notes {
		if !n.Quiet {
			out = append(out, n.Spec())
		}
	}
	return out, nil
}

// Register wires the inbox as the build's.
func Register() func() { return spec.RegisterInbox(Port{}) }

// Spec is n as the spec.Inbox port carries it.
func (n Note) Spec() spec.InboxNote {
	return spec.InboxNote{ID: n.ID, At: n.At, From: n.From, Text: n.Text, Ticket: n.Ticket}
}
