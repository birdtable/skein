package spec

import (
	"context"
	"encoding/json"
	"time"
)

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

// EngineReadingPut is a reading the worker built at At, whole: Report is the
// bytes skein status --json prints for the fleet and World the worker's last
// kept world, both as they are, which the Engine never reads into. Failed is
// the build's error where it failed, with Report and World then empty: the
// Engine keeps the reading before and says why it is not newer. Building is
// a put sent as a build starts, with nothing else set: the reading before is
// kept and handed out as rebuilding until a put that is not one replaces it.
type EngineReadingPut struct {
	Contract int             `json:"contract"`
	Project  string          `json:"project"`
	At       time.Time       `json:"at,omitzero"`
	Building bool            `json:"building,omitempty"`
	Failed   string          `json:"failed,omitempty"`
	Report   json.RawMessage `json:"report,omitempty"`
	World    json.RawMessage `json:"world,omitempty"`
}

// EngineReading is the answer to a read. None is true, and the rest empty,
// where the Engine holds no reading for the fleet yet or since it restarted:
// the caller reads live (R5: none, never an empty reading). Otherwise Report
// and World are the last whole ones, built at At; Stale is that older than
// ReadingStaleAfter with no build finished, Rebuilding that the worker is in
// a round that has not yet put its successor, and Failed why the last build
// left the reading as it was. A stale or rebuilding reading is still handed
// out, and says so; what it left unread stays unread in Report, never filled
// from the reading before.
type EngineReading struct {
	Contract   int             `json:"contract"`
	None       bool            `json:"none,omitempty"`
	At         time.Time       `json:"at,omitzero"`
	Stale      bool            `json:"stale,omitempty"`
	Rebuilding bool            `json:"rebuilding,omitempty"`
	Failed     string          `json:"failed,omitempty"`
	Report     json.RawMessage `json:"report,omitempty"`
	World      json.RawMessage `json:"world,omitempty"`
}

// ReadingRows is the Engine's keeping of each fleet's reading: the worker
// puts one, and a command reads the last. A Reading error means the Engine
// did not answer, which a caller reads as "read live", never as none.
type ReadingRows interface {
	Reading(ctx context.Context, project string) (EngineReading, error)
	PutReading(ctx context.Context, m EngineReadingPut) error
}
