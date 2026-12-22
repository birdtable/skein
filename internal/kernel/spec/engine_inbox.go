package spec

import "time"

// The Host's inbox on skein-engine's socket, a fleet's InboxRows: POST
// EngineInboxHoldPath holds one note, POST EngineInboxHeldPath reads an
// agent's held notes, and POST EngineInboxHandPath and EngineInboxDropPath
// mark notes handed out or let them go, each through the fleet's one
// writer, a note the record refuses a 400.
const (
	EngineInboxHoldPath = "/inbox/hold"
	EngineInboxHeldPath = "/inbox/held"
	EngineInboxHandPath = "/inbox/hand"
	EngineInboxDropPath = "/inbox/drop"
	// EngineInboxFleetPath reads every agent's held notes of the fleet in
	// one call (EngineInboxAsk, its Agent the page's start).
	EngineInboxFleetPath = "/inbox/fleet"
)

// EngineNoteWaitMost is the longest a read held for a note stays open: the
// wait at a stop lasts under a day.
const EngineNoteWaitMost = 24 * time.Hour

// EngineNote is a HeldNote on the socket, its fleet Project.
type EngineNote struct {
	Contract int       `json:"contract,omitempty"`
	Project  string    `json:"project"`
	Machine  string    `json:"machine"`
	Agent    string    `json:"agent"`
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	From     string    `json:"from"`
	Text     string    `json:"text"`
	Ticket   string    `json:"ticket,omitempty"`
	Quiet    bool      `json:"quiet,omitempty"`
	Seen     string    `json:"seen,omitempty"`
	Hold     string    `json:"hold,omitempty"`
	Handed   time.Time `json:"handed,omitzero"`
	Seq      int64     `json:"seq,omitempty"`
	Decides  string    `json:"decides,omitempty"`
	Opinion  string    `json:"opinion,omitempty"`
}

// NoteOf is n on the socket, carrying the contract.
func NoteOf(n HeldNote) EngineNote {
	return EngineNote{Contract: DoorVersion, Project: n.Project, Machine: n.Machine, Agent: n.Agent, ID: n.ID, At: n.At,
		From: n.From, Text: n.Text, Ticket: n.Ticket, Quiet: n.Quiet, Seen: n.Seen, Hold: n.Hold, Handed: n.Handed, Seq: n.Seq,
		Decides: n.Decides, Opinion: n.Opinion}
}

// Note is the HeldNote m carries.
func (m EngineNote) Note() HeldNote {
	return HeldNote{Project: m.Project, Machine: m.Machine, Agent: m.Agent, ID: m.ID, At: m.At, From: m.From, Text: m.Text, Ticket: m.Ticket,
		Quiet: m.Quiet, Seen: m.Seen, Hold: m.Hold, Handed: m.Handed, Seq: m.Seq, Decides: m.Decides, Opinion: m.Opinion}
}

// POST EngineInboxHeldPath also takes ?wait=<duration>: the call is held until
// the agent has no undelivered note or the wait passes, at most
// EngineWaitMost, and an Engine that does not read it answers at once. The
// ask is the same, so the door's number does not move.
//
// With ?until=note as well it is held the other way: until a note that is
// not quiet waits for the agent, marked after After where that is set, the
// agent's inbox is nudged, or the wait passes, at most EngineNoteWaitMost.
// It answers the notes marked after After, none where it was nudged. POST
// EngineInboxHandPath with no IDs is the nudge: it marks no note.
//

// EngineInboxAsk names one agent's inbox: of Agent of the fleet Project,
// held by the Host of Machine. POST EngineInboxHeldPath takes it as it is;
// EngineInboxHandPath and EngineInboxDropPath take IDs as well, and At,
// when they were handed out or let go; EngineInboxDropPath takes Why, for
// a note dropped unread. A read's After, where set, asks for the notes
// marked after it alone: the next page, after the last note of the one
// before.
type EngineInboxAsk struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Machine  string    `json:"machine"`
	Agent    string    `json:"agent"`
	IDs      []string  `json:"ids,omitempty"`
	At       time.Time `json:"at,omitzero"`
	Why      string    `json:"why,omitempty"`
	After    *int64    `json:"after,omitempty"`
}

// EngineInbox answers POST EngineInboxHeldPath: the agent's held notes, by
// mark, a page of them up to DoorPageBytes unless its one note is larger.
// More says notes follow the last of these, which the next page reads
// after.
//
// POST EngineInboxFleetPath answers it too, with the held notes of every
// agent of the fleet Project held by the Host of Machine, by agent and then
// by mark. Its ask names no agent for the first page; the next page names
// the last note's Agent and its mark as After, and reads the notes after it.
type EngineInbox struct {
	Contract int          `json:"contract"`
	Notes    []EngineNote `json:"notes"`
	More     bool         `json:"more,omitempty"`
}
