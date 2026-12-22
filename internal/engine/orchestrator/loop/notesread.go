package loop

// A read of the fleet asks after an agent's held notes in up to three
// places: its count (Counted, and again for one a stop holds asleep or
// parked), its kick, and its focus. Each is a call to the Engine, and a
// worker's rounds and a stop's waits read the whole fleet, so a quiet fleet
// of forty asked a few thousand times a minute. A read asks once an agent.

import (
	"context"
	"time"
)

// notesRead is a crew's Mail for one read: each agent's held notes asked
// once, and asked again only after the crew writes to that agent's inbox.
type notesRead struct {
	Mail
	held map[string]heldRead
}

// heldRead is one answer to Held, its error too: a read that could not be
// made is not made again in the same read.
type heldRead struct {
	held Held
	err  error
}

func notesKey(project, agent string) string { return project + "\x00" + agent }

func (m *notesRead) Held(project, agent string) (Held, error) {
	k := notesKey(project, agent)
	if r, ok := m.held[k]; ok {
		return r.held, r.err
	}
	h, err := m.Mail.Held(project, agent)
	m.held[k] = heldRead{h, err}
	return h, err
}

func (m *notesRead) Drop(ctx context.Context, project, agent, id, why string, at time.Time) error {
	delete(m.held, notesKey(project, agent))
	return m.Mail.Drop(ctx, project, agent, id, why, at)
}

func (m *notesRead) Post(ctx context.Context, project, agent string, n Note) error {
	delete(m.held, notesKey(project, agent))
	return m.Mail.Post(ctx, project, agent, n)
}

func (m *notesRead) Kick(ctx context.Context, project, agent string, at time.Time) error {
	delete(m.held, notesKey(project, agent))
	return m.Mail.Kick(ctx, project, agent, at)
}

// readNotesOnce puts c's Mail behind one read's answers and returns what
// takes it away again, at the read's end. A crew whose NotesOnce is set
// keeps them for every read after, until the command ends.
func (c *Crew) readNotesOnce() func() {
	if c.Mail == nil {
		return func() {}
	}
	if _, ok := c.Mail.(*notesRead); ok {
		return func() {} // NotesOnce's, kept from a read before
	}
	m := &notesRead{Mail: c.Mail, held: map[string]heldRead{}}
	c.Mail = m
	return func() {
		if !c.NotesOnce {
			c.Mail = m.Mail
		}
	}
}
