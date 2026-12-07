package spec

// The calls of skein-engine's socket for what a fleet's database keeps of
// the messages its agents send and the CI runs they wait on: SendLog and
// WaitRecord over the socket, each one POST naming its fleet.

import "time"

// The calls' paths. A wait is put and removed by the same message.
const (
	EngineSentPath     = "/sent"
	EngineWaitPath     = "/wait"
	EngineWaitDonePath = "/wait-done"
	EngineWaitsPath    = "/waits"
)

// EngineKept is both ports, as the engine's client implements them. A
// socket that does not answer is ErrEngineDown, a fleet it does not own
// ErrEngineNotOwned.
type EngineKept interface { //nolint:iface // port: the engine's client implements it and the commands call it, outside this package
	SendLog
	WaitRecord
}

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
