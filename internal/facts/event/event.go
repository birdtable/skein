// Package event is the shape of an event of a project's sessions or of the
// machine (schema version 1): its kinds, its line as a writer encodes it,
// and its way to skein-engine, as a row (Send) or, for the machine's
// records of outside calls, several to a request (Batch). skein-engine
// keeps them; no file here holds one. Nothing here runs a program or
// touches the network.
package event

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Version is the schema version every event carries as v.
const Version = 1

// MaxLine is the bound on one encoded event. A larger event keeps its keys
// and loses its data's long strings, each cut and marked.
const MaxLine = 8 << 10

// The kinds this build sends and reads, among them: a message received (the
// receiver's side of a message, kept so no transcript need be read for it),
// a queue's hold and admission, a resource sample and a notification sent.
const (
	SessionStart  = spec.SpoolSessionStart
	SessionEnd    = spec.SpoolSessionEnd
	TurnStart     = spec.SpoolTurnStart
	TurnEnd       = spec.SpoolTurnEnd
	TurnError     = spec.SpoolTurnError
	ToolBefore    = spec.SpoolToolBefore
	ToolAfter     = spec.SpoolToolAfter
	ToolFailed    = spec.SpoolToolFailed
	Attention     = spec.SpoolAttention
	CompactBefore = spec.SpoolCompactBefore
	CompactAfter  = spec.SpoolCompactAfter
	SubagentStart = spec.SpoolSubagentStart
	SubagentEnd   = spec.SpoolSubagentEnd
	MessageSent   = spec.SpoolMessageSent
	ModelSwitch   = spec.SpoolModelSwitch
	GuardDecision = spec.SpoolGuardDecision
	GuardUnread   = spec.SpoolGuardUnread
	// ContractMismatch is an event a hook refused because its binary and the
	// launching skein disagree on the contract version.
	ContractMismatch = spec.SpoolContractMismatch
	QueueHeld        = spec.SpoolQueueHeld
	QueueAdmitted    = spec.SpoolQueueAdmitted
	Sample           = spec.SpoolSample
	Notified         = spec.SpoolNotified
	Native           = spec.SpoolNative
	// ForgeCall is a call an agent made of the forge's program through
	// skein's shim, src SrcForge, its data the API it reached, whether
	// it wrote and whether it made something (spec.ForgeCall.Create).
	ForgeCall = spec.SpoolForgeCall
)

// SrcForge is the src of an event the forge's shim sent, and the data keys
// it writes.
const (
	SrcForge       = "forge"
	KeyForgeAPI    = "api"
	KeyForgeWrite  = "write"
	KeyForgeCreate = "create"
)

// The event's types are kernel/spec's, so a package reads events by
// spec.EventSource without importing this one.
type (
	// Proc is the session's process: $CLAUDE_PID and its start time.
	Proc = spec.SpoolProc
	// Runtime is the agent CLI and its version, where known.
	Runtime = spec.SpoolRuntime
	// An Event is one event; Str moved with it.
	Event = spec.SpoolEvent
	// A Read is the events read over a span; Of moved with it.
	Read = spec.SpoolRead
)

// EdgePrefix is the kinds the machine's edge events take, "skein.edge.<what>".
const EdgePrefix = "skein.edge."

// filled is e with v, id, ts and machine set where it left them unset, its
// time in UTC.
func filled(e Event) Event {
	if e.V == 0 {
		e.V = Version
	}
	if e.TS.IsZero() {
		e.TS = time.Now()
	}
	e.TS = e.TS.UTC()
	if e.ID == "" {
		e.ID = NewID(e.TS)
	}
	if e.Machine == "" {
		e.Machine = LocalMachine()
	}
	return e
}

// Encode is e as one line with its newline, held under MaxLine: long
// strings in data are cut until it fits.
func Encode(e Event) ([]byte, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	for limit := 2048; len(b)+1 > MaxLine && limit >= 16; limit /= 2 {
		e.Data = cutStrings(e.Data, limit)
		if b, err = json.Marshal(e); err != nil {
			return nil, err
		}
	}
	if len(b)+1 > MaxLine {
		return nil, fmt.Errorf("an event of kind %q does not fit a line", e.Kind)
	}
	return append(b, '\n'), nil
}

func cutStrings(d map[string]any, limit int) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		if s, ok := v.(string); ok && len(s) > limit {
			v = s[:validCut(s, limit)] + "… [cut]"
		}
		out[k] = v
	}
	return out
}

// validCut is the largest index at or below n that starts a rune.
func validCut(s string, n int) int {
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return n
}

// ErrVersion is a line of a schema this build does not read: refused,
// never misread.
var ErrVersion = errors.New("an event of a later schema")

// Parse is one line. A torn or foreign line is an error the reader counts.
func Parse(line []byte) (Event, error) {
	var e Event
	if err := json.Unmarshal(line, &e); err != nil {
		return Event{}, err
	}
	switch {
	case e.V != Version:
		return Event{}, fmt.Errorf("%w: v %d", ErrVersion, e.V)
	case e.Kind == "" || e.TS.IsZero():
		return Event{}, errors.New("an event with no kind or time")
	case e.Machine == "":
		return Event{}, errors.New("an event that names no machine")
	}
	if e.DataBlob != "" || e.DataBytes != 0 {
		return Event{}, errors.New("a line that names content, which no line keeps")
	}
	return e, nil
}

// NewID is a ULID for t, oklog's: 48 bits of milliseconds, then 80
// random, in Crockford's base32, so ids sort by time. A time before 1970
// takes the epoch's milliseconds. It is unsent's, which the hook keeps.
func NewID(t time.Time) string { return unsent.NewID(t) }

// LocalMachine is the machine a new event names, this one: its host name up to
// the first dot, lower case, "local" when it has none. It is not Machine, the "_machine"
// scope's folder. It is unsent's, which the hook keeps.
func LocalMachine() string { return unsent.LocalMachine() }
