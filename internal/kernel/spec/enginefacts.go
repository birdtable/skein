package spec

import (
	"errors"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
)

// The paths of a fleet's facts on skein-engine's socket: POST
// EngineFactsHeldPath asks where the record holds a file (EngineFactsAsk,
// answered by an EngineFactsHeld), and POST EngineFactsPutPath writes what
// its feeders read (EngineFactsPut, answered by an EngineFactsRound).
const (
	EngineFactsHeldPath = "/facts/held"
	EngineFactsPutPath  = "/facts/put"
)

// ErrNoFacts is a fleet whose database keeps no facts: it holds no file,
// and takes none.
var ErrNoFacts = errors.New("this fleet's database keeps no facts")

// EngineFactsMax is the most bytes a facts put's body may hold: a feeder
// cuts its puts under it.
const EngineFactsMax = 32 << 20

// EngineFactsAsk is FactsHeld's question of the fleet Project.
type EngineFactsAsk struct {
	Contract int                   `json:"contract"`
	Project  string                `json:"project"`
	ID       transcriptfact.FileID `json:"id"`
	Read     FactRead              `json:"read"`
}

// EngineFactsHeld is FactsHeld's answer: where the record holds the file,
// false for nowhere.
type EngineFactsHeld struct {
	Contract int                 `json:"contract"`
	Held     transcriptfact.Held `json:"held"`
	OK       bool                `json:"ok"`
}

// EngineFactsPut is PutFacts' write into the fleet Project.
type EngineFactsPut struct {
	Contract int         `json:"contract"`
	Project  string      `json:"project"`
	Notes    []FactNote  `json:"notes"`
	Sweeps   []FactSweep `json:"sweeps"`
}

// EngineFactsRound is PutFacts' answer.
type EngineFactsRound struct {
	Contract int       `json:"contract"`
	Round    FactRound `json:"round"`
}
