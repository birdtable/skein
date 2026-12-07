package spec

import (
	"context"
	"time"
)

// QueueRows is a fleet's queue as its Orchestrator writes it. PutQueued
// writes one row: a row with a Seq at that seq, and a row with none over
// its agent's open row of its action, the one not done, keeping its seq
// and when it was made, or else at the fleet's next seq. A row the Host
// holds stays held when it is put waiting. A row put done where none is
// open writes nothing, and is no error. Queued is the fleet's rows not
// done, in seq order.
type QueueRows interface {
	PutQueued(ctx context.Context, q Queued) error
	Queued(ctx context.Context, project string) ([]Queued, error)
}

// QueueStart is the queue's action of a start, a resume among them.
const QueueStart = "start"

// The queue's states: a row waiting to be sent, one the Host of its
// machine holds, one sent, and one done.
const (
	QueueWaiting = "waiting"
	QueueHeld    = "held"
	QueueSent    = "sent"
	QueueDone    = "done"
)

// The socket's calls on a fleet's queue and timers, as its Orchestrator
// writes them: a put of one queue row, the read of the rows not done, and
// a put of one timer.
const (
	EngineQueueRowPath  = "/queue"
	EngineQueueOpenPath = "/queue/open"
	EngineTimerPath     = "/timer"
)

// EngineQueueRow is a Queued on the socket, its fleet Project. A Seq of 0
// asks the fleet for its next.
type EngineQueueRow struct {
	Contract  int       `json:"contract"`
	Project   string    `json:"project"`
	Seq       int64     `json:"seq"`
	Action    string    `json:"action"`
	Agent     string    `json:"agent"`
	WorkItem  string    `json:"work_item,omitempty"`
	Machine   string    `json:"machine,omitempty"`
	NotBefore time.Time `json:"not_before,omitzero"`
	State     string    `json:"state"`
	Attempts  int       `json:"attempts"`
	CreatedAt time.Time `json:"created_at"`
}

// Row is m's queue row.
func (m EngineQueueRow) Row() Queued {
	return Queued{Project: m.Project, Seq: m.Seq, Action: m.Action, Agent: m.Agent, WorkItem: m.WorkItem,
		Machine: m.Machine, NotBefore: m.NotBefore, State: m.State, Attempts: m.Attempts, CreatedAt: m.CreatedAt}
}

// QueuedOf is q as the socket carries it.
func QueuedOf(q Queued) EngineQueueRow {
	return EngineQueueRow{Contract: ContractVersion, Project: q.Project, Seq: q.Seq, Action: q.Action, Agent: q.Agent,
		WorkItem: q.WorkItem, Machine: q.Machine, NotBefore: q.NotBefore, State: q.State, Attempts: q.Attempts,
		CreatedAt: q.CreatedAt}
}

// EngineQueueAsk asks for Project's queue rows that are not done.
type EngineQueueAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineQueue answers it: the rows in seq order, empty where none is open.
type EngineQueue struct {
	Contract int              `json:"contract"`
	Rows     []EngineQueueRow `json:"rows"`
}

// QueueOf is rows as the read answers them.
func QueueOf(rows []Queued) EngineQueue {
	out := EngineQueue{Contract: ContractVersion, Rows: make([]EngineQueueRow, 0, len(rows))}
	for _, q := range rows {
		out.Rows = append(out.Rows, QueuedOf(q))
	}
	return out
}

// Queued is m's rows.
func (m EngineQueue) Queued() []Queued {
	out := make([]Queued, 0, len(m.Rows))
	for _, r := range m.Rows {
		out = append(out, r.Row())
	}
	return out
}

// EngineTimer is a Timer on the socket, its fleet Project; Every is in
// microseconds, as the record keeps it, 0 for a timer that fires once.
type EngineTimer struct {
	Contract    int       `json:"contract"`
	Project     string    `json:"project"`
	Name        string    `json:"name"`
	EveryUS     int64     `json:"every_us"`
	FiresAt     time.Time `json:"fires_at"`
	Action      string    `json:"action"`
	Agent       string    `json:"agent,omitempty"`
	LastFiredAt time.Time `json:"last_fired_at,omitzero"`
}

// Row is m's timers row.
func (m EngineTimer) Row() Timer {
	return Timer{Project: m.Project, Name: m.Name, Every: time.Duration(m.EveryUS) * time.Microsecond, FiresAt: m.FiresAt,
		Action: m.Action, Agent: m.Agent, LastFiredAt: m.LastFiredAt}
}

// TimerOf is t as the socket carries it.
func TimerOf(t Timer) EngineTimer {
	return EngineTimer{Contract: ContractVersion, Project: t.Project, Name: t.Name, EveryUS: t.Every.Microseconds(),
		FiresAt: t.FiresAt, Action: t.Action, Agent: t.Agent, LastFiredAt: t.LastFiredAt}
}
