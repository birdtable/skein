package spec

// The engine's log, as a Read of a running engine answers it and as a
// command reads it from the file once the engine is down.

import "context"

const (
	// EngineLogPath is the socket's Read of the log's end.
	EngineLogPath = "/log"
	// EngineLogLines is how many of the log's last lines either read gives.
	EngineLogLines = 50
)

// EngineLog is the answer at EngineLogPath.
type EngineLog struct {
	Contract int      `json:"contract"`
	Lines    []string `json:"lines"`
}

// EngineLogs asks a running engine for the end of its log.
type EngineLogs interface { //nolint:iface // port: the engine's client implements it and the command calls it, outside this package
	Log(ctx context.Context) (EngineLog, error)
}
