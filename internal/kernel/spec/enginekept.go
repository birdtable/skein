package spec

// The calls of skein-engine's socket for the messages agents send, counted
// in the machine's database, and the CI runs they wait on, kept in their
// fleet's: SendLog and WaitRecord over the socket, each one POST.

import (
	"context"
	"fmt"
	"time"
)

// The calls' paths. A wait is put and removed by the same message.
const (
	EngineSentPath     = "/sent"
	EngineWaitPath     = "/wait"
	EngineWaitDonePath = "/wait-done"
	EngineWaitsPath    = "/waits"
	EngineProbePath    = "/probe"
	EngineProbesPath   = "/probes"
)

// EngineKept is the three ports, as the engine's client implements them. A
// socket that does not answer is ErrEngineDown. A wait of a fleet the
// engine does not own is ErrEngineNotOwned; a send is counted whichever
// fleets it owns.
type EngineKept interface {
	SendLog
	WaitRecord
	ProbeRecord
}

// UnwiredKept is an EngineKept with no engine to ask: each call is
// ErrEngineDown.
type UnwiredKept struct{}

var _ EngineKept = UnwiredKept{}

func (UnwiredKept) down() error { return fmt.Errorf("%w: none is wired", ErrEngineDown) }

// CountSend is SendLog's.
func (u UnwiredKept) CountSend(context.Context, SendCount) (int, error) { return 0, u.down() }

// PutWait is WaitRecord's.
func (u UnwiredKept) PutWait(context.Context, string, Wait) error { return u.down() }

// RemoveWait is WaitRecord's.
func (u UnwiredKept) RemoveWait(context.Context, string, Wait) error { return u.down() }

// Waits is WaitRecord's.
func (u UnwiredKept) Waits(context.Context, string) ([]Wait, error) { return nil, u.down() }

// PutProbe is ProbeRecord's.
func (u UnwiredKept) PutProbe(context.Context, string, ProbeState) error { return u.down() }

// Probes is ProbeRecord's.
func (u UnwiredKept) Probes(context.Context, string) ([]ProbeState, error) { return nil, u.down() }

// EngineSent asks the engine to count one message before it is sent, and
// to record it where the count is under the limit: a SendCount.
type EngineSent struct {
	Contract int           `json:"contract"`
	Project  string        `json:"project"`
	Agent    string        `json:"agent"`
	To       string        `json:"to"`
	At       time.Time     `json:"at"`
	Window   time.Duration `json:"window"`
	Limit    int           `json:"limit"`
}

// Count is m's SendCount.
func (m EngineSent) Count() SendCount {
	return SendCount{Project: m.Project, Agent: m.Agent, To: m.To, At: m.At, Window: m.Window, Limit: m.Limit}
}

// EngineSentCount answers it: the sends to that receiver inside the window
// before this one.
type EngineSentCount struct {
	Contract int `json:"contract"`
	Before   int `json:"before"`
}

// EngineWait names one wait of the fleet Project, to put or to remove.
type EngineWait struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Wait     Wait   `json:"wait"`
}

// EngineWaitsAsk asks for the waits of the fleet Project.
type EngineWaitsAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineWaits answers it: the fleet's waits as they have committed, empty
// where it has none.
type EngineWaits struct {
	Contract int    `json:"contract"`
	Rows     []Wait `json:"rows"`
}

// EngineProbe names one probe's state of the fleet Project, to put.
type EngineProbe struct {
	Contract int        `json:"contract"`
	Project  string     `json:"project"`
	State    ProbeState `json:"state"`
}

// EngineProbesAsk asks for the probe states of the fleet Project.
type EngineProbesAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineProbes answers it: the fleet's probe states as they have committed,
// empty where it has none.
type EngineProbes struct {
	Contract int          `json:"contract"`
	Rows     []ProbeState `json:"rows"`
}
