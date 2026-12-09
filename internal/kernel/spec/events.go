package spec

import "time"

// What an event holds, and the port a package reads events through (D1):
// report, talk and watch read them by an EventSource handed in, never by
// facts/event, which keeps Parse, the schema version and the send. The
// names carry Spool because Event, Runtime and kernel/fact's Event already
// name other things.

// An EventSource reads a project's spooled events over a span.
type EventSource interface { //nolint:iface // port: implemented and asserted outside this package
	// Between is project's events from from to to, inclusive, oldest first,
	// with what could not be read beside them. A day with no file is an
	// empty one.
	Between(project string, from, to time.Time) (SpoolRead, error)
}

// A SpoolRead is what the spool held over a span: its events oldest first,
// the lines that did not parse, the lines of a later schema, and the days
// that could not be read.
type SpoolRead struct {
	Events []SpoolEvent
	Torn   int
	Later  int // lines of a later schema, refused
	Unread []string
	// Behind says what beside the spool did not answer, so the events are
	// the spool's alone.
	Behind []string
}

// Of is r's events of agent, oldest first.
func (r SpoolRead) Of(agent string) []SpoolEvent {
	var out []SpoolEvent
	for _, e := range r.Events {
		if e.Agent == agent {
			out = append(out, e)
		}
	}
	return out
}

// SpoolProc is the session's process: $CLAUDE_PID and its start time.
type SpoolProc struct {
	PID   int    `json:"pid"`
	Start string `json:"start,omitempty"`
}

// SpoolRuntime is the agent CLI and its version, where known.
type SpoolRuntime struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// A SpoolEvent is one line. A key that was not read is left out, and a
// reader reads it as unread, never 0 or false.
type SpoolEvent struct {
	V          int            `json:"v"`
	ID         string         `json:"id"`
	TS         time.Time      `json:"ts"`
	Project    string         `json:"project"`
	Machine    string         `json:"machine,omitempty"` // the machine that wrote the line: optional, so an old line reads with "" and the reader names it the local machine
	Agent      string         `json:"agent,omitempty"`
	StartID    string         `json:"start_id,omitempty"`
	InstanceOf string         `json:"instance_of,omitempty"`
	Runtime    *SpoolRuntime  `json:"runtime,omitempty"`
	Session    string         `json:"session,omitempty"`
	Step       string         `json:"step,omitempty"`           // the turn's step, where the runtime names one: optional, so a v1 line without it reads with ""
	RunID      string         `json:"run_id,omitempty"`         // the run the event is part of: optional, as step is
	ConfigVer  string         `json:"config_version,omitempty"` // the effective config's version the run started on: optional, as step is
	Proc       *SpoolProc     `json:"proc,omitempty"`
	Cwd        string         `json:"cwd,omitempty"`
	Kind       string         `json:"kind"`
	Src        string         `json:"src"`
	Native     string         `json:"native,omitempty"`
	Data       map[string]any `json:"data,omitempty"`
	// DataBlob is the sha256 of data kept apart, for an event its data would
	// not fit, and DataBytes its size; both unset otherwise. No line keeps
	// either: Parse refuses one that names them.
	DataBlob  string `json:"data_blob,omitempty"`
	DataBytes int    `json:"data_bytes,omitempty"`
}

// Str is data's key as a string, "" when unset or not one.
func (e SpoolEvent) Str(key string) string {
	if s, ok := e.Data[key].(string); ok {
		return s
	}
	return ""
}
