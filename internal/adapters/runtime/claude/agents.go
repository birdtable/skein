package claude

// `claude agents --json`, read tolerantly: a key skein
// does not know is ignored, a key that is missing or of another type is
// unread, never a zero, and the shape is checked against the versions it
// was read in (compat.go).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The bounds on what the list may hold: a session list is a few dozen
// entries, each a few hundred bytes.
const (
	MaxListed = 5000    // entries in one list
	MaxField  = 4 << 10 // one string value
)

// The keys the list holds, as read from 2.1.304 and its docs.
const (
	keySessionID  = "sessionId"
	keyPID        = "pid"
	keyCwd        = "cwd"
	keyName       = "name"
	keyKind       = "kind"
	keyStatus     = "status"
	keyWaitingFor = "waitingFor"
	keyStartedAt  = "startedAt"
	keyID         = "id"
	keyState      = "state"
)

// A Listed is one entry of the list. Unread names each key that was
// missing, of another type or too long: its field is left empty.
type Listed struct {
	Record spec.Session
	Unread []string
}

// listedRaw holds each known key undecoded, so a key of the wrong type
// costs that key and not the entry. Unknown keys are dropped by the
// decoder, so no map grows with what the list holds.
type listedRaw struct {
	SessionID  json.RawMessage `json:"sessionId"`
	PID        json.RawMessage `json:"pid"`
	Cwd        json.RawMessage `json:"cwd"`
	Name       json.RawMessage `json:"name"`
	Kind       json.RawMessage `json:"kind"`
	Status     json.RawMessage `json:"status"`
	WaitingFor json.RawMessage `json:"waitingFor"`
	StartedAt  json.RawMessage `json:"startedAt"`
	ID         json.RawMessage `json:"id"`
	State      json.RawMessage `json:"state"`
}

// ErrNotAList is output that is not a JSON array.
var ErrNotAList = errors.New("claude agents --json did not print a JSON array")

// ParseAgents reads the list. An entry that is not an object is counted in
// bad and skipped; output that is not an array is ErrNotAList.
func ParseAgents(b []byte) (out []Listed, bad int, err error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrNotAList, err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, 0, ErrNotAList
	}
	for dec.More() {
		if len(out)+bad >= MaxListed {
			return nil, 0, fmt.Errorf("claude agents --json listed more than %d sessions", MaxListed)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, 0, fmt.Errorf("%w: %w", ErrNotAList, err)
		}
		l, ok := parseListed(raw)
		if !ok {
			bad++
			continue
		}
		out = append(out, l)
	}
	if _, err := dec.Token(); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrNotAList, err)
	}
	if dec.More() {
		return nil, 0, fmt.Errorf("%w: something follows the array", ErrNotAList)
	}
	return out, bad, nil
}

func parseListed(b json.RawMessage) (Listed, bool) {
	if t := bytes.TrimSpace(b); len(t) == 0 || t[0] != '{' {
		return Listed{}, false
	}
	var raw listedRaw
	if json.Unmarshal(b, &raw) != nil {
		return Listed{}, false
	}
	var l Listed
	r := &l.Record
	str := func(key string, v json.RawMessage, into *string, optional bool) {
		if len(v) == 0 || string(v) == "null" {
			if !optional {
				l.Unread = append(l.Unread, key)
			}
			return
		}
		var s string
		if json.Unmarshal(v, &s) != nil || len(s) > MaxField || strings.ContainsRune(s, 0) {
			l.Unread = append(l.Unread, key)
			return
		}
		*into = s
	}
	num := func(key string, v json.RawMessage, optional bool) (int64, bool) {
		if len(v) == 0 || string(v) == "null" {
			if !optional {
				l.Unread = append(l.Unread, key)
			}
			return 0, false
		}
		var n json.Number
		// A number written as a string is another type, so unread.
		if v[0] == '"' || json.Unmarshal(v, &n) != nil {
			l.Unread = append(l.Unread, key)
			return 0, false
		}
		i, err := n.Int64()
		if err != nil || i < 0 {
			l.Unread = append(l.Unread, key)
			return 0, false
		}
		return i, true
	}
	str(keySessionID, raw.SessionID, &r.SessionID, false)
	str(keyCwd, raw.Cwd, &r.Cwd, false)
	str(keyName, raw.Name, &r.Name, true)
	str(keyKind, raw.Kind, &r.Kind, false)
	str(keyStatus, raw.Status, &r.Status, false)
	// waitingFor is only on a waiting entry, and id and state only on a
	// background one: their absence is not a gap.
	str(keyWaitingFor, raw.WaitingFor, &r.WaitingFor, true)
	str(keyID, raw.ID, &r.ShortID, true)
	str(keyState, raw.State, &r.BgState, true)
	// A finished background session has no process, so no pid.
	if pid, ok := num(keyPID, raw.PID, r.BgState != ""); ok && pid <= 1<<31-1 {
		r.PID = int(pid)
	}
	if at, ok := num(keyStartedAt, raw.StartedAt, false); ok {
		r.StartedAt = at
	}
	return l, true
}

// read is the list's entry as a spec.SessionRead in home: an entry that names
// neither a session nor a process stands for nothing skein can match, and
// is kept as unread, never as idle.
func (l Listed) read(home string) spec.SessionRead {
	rd := spec.SessionRead{Path: "claude agents --json", Record: l.Record, Source: spec.SourceList, Home: home}
	if home != "" {
		rd.Path += " (" + home + ")"
	}
	switch {
	case l.Record.SessionID == "" && l.Record.PID <= 0:
		rd.Err = fmt.Errorf("the list's entry names no session and no process (unread: %s)", strings.Join(l.Unread, ", "))
	case l.Record.Cwd == "":
		rd.Err = errors.New("the list's entry names no folder")
	}
	return rd
}
