package spec

import "context"

// EngineStreamPath is where skein-engine's socket streams its commits, one
// JSON line a Moved, from after the cursor its query names.
const EngineStreamPath = "/stream"

// A StreamCursor is a place in skein-engine's stream of commits: Run is the
// engine process that counted it, and Seq its count of commits so far. A
// caller keeps it and hands it back, and never reads into it. The zero
// StreamCursor is the stream's start: what commits from now on.
type StreamCursor struct {
	Run string `json:"run,omitempty"`
	Seq int64  `json:"seq,omitempty"`
}

// A Moved says that Table of the fleet Project moved, and where in the
// stream: never the rows, which a reader reads through the Read API. A
// Table of "" is "read the whole fleet again": what a reader is told for
// each fleet the engine owns when its cursor can't be resumed, as after the
// engine restarted, or past what the engine still keeps.
type Moved struct {
	Project string       `json:"project"`
	Table   string       `json:"table"`
	Cursor  StreamCursor `json:"cursor"`
}

// EngineStream follows skein-engine's commits after a cursor: a Moved for
// each table of each owned fleet that moved, in order, on a channel closed
// when ctx ends or the engine stops. A reader slower than the commits is
// never waited for: what it has not taken folds into one Moved per fleet
// and table, the latest.
type EngineStream interface { //nolint:iface // port: the engine and its client implement it, and the view and the commands follow it, outside this package
	Follow(ctx context.Context, after StreamCursor) (<-chan Moved, error)
}
