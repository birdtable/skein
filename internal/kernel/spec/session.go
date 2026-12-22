package spec

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A Session is what a runtime says of one of its sessions while it runs:
// its process, its conversation, its folder and its status. The runtime's
// adapter reads it from its own files and list; every
// layer above takes this value and never the runtime's format.
type Session struct {
	PID             int
	ProcStart       string
	SessionID       string
	Cwd             string
	Name            string
	Status          string
	StartedAt       int64
	StatusUpdatedAt int64
	Version         string
	// RemoteLink is the id of the session's Remote Control link, "" for one
	// that is not linked. Only the session's record holds it, with Version:
	// where Version is "" too, no record was read and the link is unread.
	RemoteLink string

	// What only the runtime's list holds: the kind
	// (interactive or background), why a session waits, and for a
	// background session its short id and its state.
	Kind       string
	WaitingFor string
	ShortID    string
	BgState    string
}

// The statuses a session holds.
const (
	StatusBusy    = "busy"
	StatusIdle    = "idle"
	StatusWaiting = "waiting"
)

// Since is when the session's status was last set, zero when it does not say.
func (s Session) Since() time.Time {
	if s.StatusUpdatedAt <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(s.StatusUpdatedAt)
}

// A SessionRead is one session as read: the session, or why it could not be
// read. One that could not be read is kept, never dropped, so the session it
// stands for shows as unknown and not as missing (R5).
type SessionRead struct {
	Path   string
	Record Session
	Err    error

	// Source is where it came from: SourceList for the runtime's own list,
	// SourceRecord for a record file.
	Source string
	// Home is the label of the config home it was read in, "" where only
	// one home is read.
	Home string
	// Also are the other homes the same session id was seen in: the
	// account switcher moved it, or a profile shares the default home's
	// folders. The freshest reading is the one kept.
	Also []string
	// Procs are the sessions of other processes (other pids) that name the
	// same session id, which dedupe folds into this reading: a second
	// process that resumed the conversation.
	Procs []Session
	// Torn is a record file that held more after the record: the runtime
	// rewrote it in place over a longer one and left the old tail, which
	// its own list then can't read. The record is what it wrote
	// last.
	Torn bool
}

// The sources a SessionRead names.
const (
	SourceList   = "list"
	SourceRecord = "record"
)

// PID is the session's pid, or the one its file is named for when the
// record could not be read.
func (r SessionRead) PID() int {
	if r.Record.PID > 0 {
		return r.Record.PID
	}
	n, _ := strconv.Atoi(strings.TrimSuffix(filepath.Base(r.Path), ".json"))
	return n
}

// A Liveness says whether pid is still the process that started at start, as
// the process table names a start: No once the pid is gone or taken by a
// later process, Unread when the table could not be read. An empty start
// has nothing to compare, so a live pid is Yes. The domain is handed one;
// proc.Alive is the machine's.
type Liveness func(pid int, start string) Tri
