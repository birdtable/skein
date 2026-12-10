package spec

import "time"

// A fleet's reading is what its commands and pages build side by side today:
// the status report with its unread markers. The Engine keeps the last whole
// one a fleet's worker put, and hands it out with its age: a read costs one
// call, never a rebuild.
//
// EngineReadingPutPath keeps an EngineReadingPut, which only the fleet's own
// worker sends after a round that built one; EngineReadingReadPath answers an
// EngineLaunchAsk of project (its Name empty) with an EngineReading. Neither
// opens the fleet's database.
const (
	EngineReadingPutPath  = "/reading/put"
	EngineReadingReadPath = "/reading/read"
)

// ReadingStaleAfter is how old a reading may be before the Engine says it is
// stale: a round runs every few seconds, and a worker that is stuck or down
// stops putting.
const ReadingStaleAfter = 15 * time.Second

// EngineReadingPut is a reading the worker built at At, whole, as the JSON
// of the report: the Engine keeps it as it is, never reads into it.
type EngineReadingPut struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	At       time.Time `json:"at"`
	Reading  []byte    `json:"reading"`
}

// EngineReading is the answer to a read. Held is false, and every other field
// empty, where the Engine has none for the fleet yet or since it restarted:
// the caller reads live (R5: none, never an empty reading). Where Held, Reading
// is the last whole one and At its time; Age is how old it is as the Engine
// answers, Stale is Age past ReadingStaleAfter, and Rebuilding says the
// worker is in a round that has not yet put its successor. A stale or
// rebuilding reading is still handed out, and says so.
type EngineReading struct {
	Contract   int           `json:"contract"`
	Held       bool          `json:"held"`
	At         time.Time     `json:"at,omitzero"`
	Age        time.Duration `json:"age,omitempty"`
	Stale      bool          `json:"stale,omitempty"`
	Rebuilding bool          `json:"rebuilding,omitempty"`
	Reading    []byte        `json:"reading,omitempty"`
}
