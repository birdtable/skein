package spec

import (
	"context"
	"errors"
	"time"
)

// Where skein-engine's socket is, in the folder EngineSocketFolder of
// skein's state folder, and the paths of the calls it answers.
const (
	EngineSocketFolder = "engine"
	EngineSocketName   = "engine.sock"
	EngineUpPath       = "/up"
	EngineFleetsPath   = "/fleets"
	EngineOwnPath      = "/own"
	EngineLetGoPath    = "/let-go"
)

// The messages skein-engine's socket takes and gives, as JSON. Each carries
// Contract, ContractVersion, the one number they carry: the engine refuses
// a request of another contract.

// EngineUp answers "are you up": the contract the engine speaks.
type EngineUp struct {
	Contract int `json:"contract"`
}

// EngineOwn asks the engine to own a fleet: its name, as skein.toml allows
// a project's, and its roster file, an absolute path.
type EngineOwn struct {
	Contract int    `json:"contract"`
	Name     string `json:"name"`
	File     string `json:"file"`
}

// EngineLetGo asks the engine to let the fleet it owns by Name go.
type EngineLetGo struct {
	Contract int    `json:"contract"`
	Name     string `json:"name"`
}

// EngineFleet is a fleet the engine owns: its name, its roster file and
// since when.
type EngineFleet struct {
	Name  string    `json:"name"`
	File  string    `json:"file"`
	Since time.Time `json:"since"`
}

// EngineFleets answers an own, a let-go and the read of what the engine
// owns: every fleet it owns after the call, by name.
type EngineFleets struct {
	Contract int           `json:"contract"`
	Fleets   []EngineFleet `json:"fleets"`
}

// EngineRefusal is a request the engine refused, and why.
type EngineRefusal struct {
	Contract int    `json:"contract"`
	Error    string `json:"error"`
}

// ErrEngineDown is skein-engine's socket that is not there or takes no
// call: no engine is up to answer.
var ErrEngineDown = errors.New("skein-engine does not answer on its socket")

// ErrEngineNotOwned is a let-go of a fleet the engine does not own.
var ErrEngineNotOwned = errors.New("skein-engine does not own that fleet")

// An EngineDoor is a client of skein-engine's socket, as cmd/skein wires
// it. Each call is one request: Up asks "are you up" and holds the answer
// to ContractVersion, Own asks the engine to own a fleet and LetGo to let
// one go, each answering every fleet it owns after the call. A socket that
// does not answer is ErrEngineDown, a let-go of a fleet not owned is
// ErrEngineNotOwned, and any other refusal is the engine's words.
type EngineDoor interface { //nolint:iface // port: the engine's client implements it and the commands call it, outside this package
	Up(ctx context.Context) error
	Own(ctx context.Context, name, file string) (EngineFleets, error)
	LetGo(ctx context.Context, name string) (EngineFleets, error)
}
