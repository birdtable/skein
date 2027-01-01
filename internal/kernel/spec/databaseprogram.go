package spec

import (
	"errors"
	"time"
)

// ErrDatabaseDown is a skein-database that did not answer: none runs, or it
// is starting, ending or hung.
var ErrDatabaseDown = errors.New("skein-database gave no answer")

// ErrNotWriter is a write refused for who sent it: skein-database takes
// writes from the installed skein-engine that holds the Engine's lock alone,
// and asking the same skein-database again changes nothing.
var ErrNotWriter = errors.New("this process may not write to skein's databases")

// ErrDatabaseReplaced is a message meant for a copy of the database that a
// restore has replaced. Nothing of it was stored, and what it was decided on
// is to be read again.
var ErrDatabaseReplaced = errors.New("the database was replaced by a restore, and is not read again yet")

// ErrQueueFull is a write not taken, so it is never stored: as many wait for
// skein-database as the asker's queue holds.
var ErrQueueFull = errors.New("too many writes wait for skein-database")

// DatabaseProgram is the program that holds skein's databases: one a user on
// a machine, started by a person's command or by the Engine, and never by an
// agent's command.
const DatabaseProgram = "skein-database"

// Where skein-database is found. DatabaseLockName is its lock in skein's
// state folder, with a note beside it (DatabaseHold) naming who holds it;
// DatabaseSocketRecord, in the state folder's DatabaseSocketFolder, holds its
// socket's path; DatabaseSocketName is that socket in skein's sockets folder.
const (
	DatabaseLockName     = "database.lock"
	DatabaseSocketFolder = "database"
	DatabaseSocketRecord = "socket"
	DatabaseSocketName   = "db.sock"
)

// DatabaseLogFile is its day log and DatabasePanicFile what it printed
// outside that log, a panic's trace, both in the Engine's folder, where the
// Engine's own lie. DatabaseDayLogEnv is set, to "1", by whoever starts it
// detached, and sends its streams to the day log, as EngineDayLogEnv does.
const (
	DatabaseLogFile   = "database.log"
	DatabasePanicFile = "database-panic.log"
	DatabaseDayLogEnv = "SKEIN_DATABASE_DAY_LOG"
)

// DatabaseRest is how long it stays after its last connection closed.
const DatabaseRest = 5 * time.Minute

// DatabaseHungAfter is how long the holder of its lock may answer nothing and
// note no step, counted in time awake, before it is ended.
const DatabaseHungAfter = 30 * time.Second

// DatabaseStopWait is how long one a person stops gets to answer what it was
// asked and close its databases, before it is killed.
const DatabaseStopWait = 30 * time.Second

// What it answers: DatabaseHealthPath a DatabaseHealth, from memory, and
// DatabaseOpenPath, a DatabaseOpen put to it, once that database is open.
// DatabaseAskPath, followed by a database's name as DatabaseOpen names it,
// takes a DatabaseMessage that asks and answers a DatabaseAnswer, and
// DatabaseWritePath, followed by the same, one that writes, from the
// program that may write: DatabaseWriterHeader names its process.
const (
	DatabaseHealthPath = "/health"
	DatabaseOpenPath   = "/open"
	DatabaseAskPath    = "/ask/"
	DatabaseAskName    = "database" // the name in the path, as a mux calls it
	DatabaseWritePath  = "/write/"
	// DatabaseUpkeepPath, followed by a database's name, takes one of
	// DatabaseUpkeep, from an agent LastBackup alone.
	DatabaseUpkeepPath = "/upkeep/"
	// DatabaseSettledPath takes a DatabaseSettled, from the program that may
	// write alone.
	DatabaseSettledPath = "/settled"
	// DatabaseFootprintsPath answers a DatabaseFootprints.
	DatabaseFootprintsPath = "/footprints"
	// DatabaseQuestionPath takes a Question and answers a QuestionAnswer.
	// Anyone of the same user may ask.
	DatabaseQuestionPath = "/question"
	// DatabaseStreamPath streams its commits, one JSON line each: first a
	// DatabaseStreamOpen, then a Moved for each, from after the cursor the
	// query's run and seq name. Anyone of the same user may follow it.
	DatabaseStreamPath = "/stream"
	// DatabaseAgentHeader names the agent in whose session the sender runs.
	DatabaseAgentHeader = "Skein-Agent"
	// DatabaseWriterHeader is the writer's process id, read only on a system
	// that names no process at the other end of a socket.
	DatabaseWriterHeader = "Skein-Writer-Pid"
)

// DatabaseStreamOpen is the first line of its stream: the messages' version.
type DatabaseStreamOpen struct {
	Version int `json:"version"`
}

// DatabaseHold is what its lock's note says of the process that holds it:
// Start, when that process started, as the process table says it ("" where
// the system does not), and Step, what it is at. A step that changes is
// progress.
type DatabaseHold struct {
	Start string `json:"start,omitempty"`
	Step  string `json:"step"`
}

// DatabaseHealth is what it says of itself. Waiting is how many files of
// events the hooks left wait to be taken in, and WaitingUnread why that could
// not be counted.
type DatabaseHealth struct {
	PID     int              `json:"pid"`
	Build   string           `json:"build"`
	Program string           `json:"program,omitempty"` // the file it runs from, "" where it can't be read
	Since   time.Time        `json:"since"`
	Broken  []BrokenDatabase `json:"broken,omitempty"`
	// Commits is how many transactions of writes each open database has had
	// since it was opened, by its name: what storing a hook call costs.
	Commits       map[string]int64 `json:"commits,omitempty"`
	Waiting       int              `json:"waiting"`
	WaitingUnread string           `json:"waiting_unread,omitempty"`
	// EngineAwaySince is nil while the Engine is connected.
	EngineAwaySince *time.Time `json:"engine_away_since,omitempty"`
}

// Every answer of skein-database carries these. DatabaseEngineAwayHeader, an
// RFC 3339 time, says the Engine is not connected since then, and is absent
// while it is. DatabaseEventsHeader is how many events wait to be taken in, or
// DatabaseEventsUnread.
const (
	DatabaseEngineAwayHeader = "Skein-Engine-Away-Since"
	DatabaseEventsHeader     = "Skein-Events-Waiting"
	DatabaseEventsUnread     = "unread"
)

// DatabaseStanding is how good an answer is, read from those headers.
type DatabaseStanding struct {
	EngineAwaySince time.Time // zero while the Engine is connected
	EventsWaiting   int
	EventsUnread    bool // EventsWaiting is then no count
}

// BrokenDatabase is a database that did not open, the last time it was asked
// for, and why. The others are served all the same.
type BrokenDatabase struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// DatabaseOpen names a database to open: "machine", or "fleet-<name>". Make
// has a fleet's made where there is none, which the program that may write
// alone may ask.
type DatabaseOpen struct {
	Database string `json:"database"`
	Make     bool   `json:"make,omitempty"`
}

// DatabaseSettled is the Engine's word on the upkeep settings: Databases are
// those whose row it has just left as the settings files say, the machine's
// among them or none counts. It says so again after each look at the files,
// and each word takes the place of the one before. skein-database sweeps and
// backs up on its own schedule only while the Engine that said it is
// connected: rows an earlier Engine left may keep less than a person now
// asks for.
type DatabaseSettled struct {
	Databases []string `json:"databases"`
}

// DatabaseFootprints is what each database it has open takes, the machine's
// first and then each fleet's by name, read for this answer. One a restore
// holds is left out. It opens none.
type DatabaseFootprints struct {
	Databases []EngineDatabase `json:"databases"`
}

// DatabaseProgramRefusal is the program's answer that is not a 200, in
// words. A database's own refusal of a message is a DatabaseRefusal, whose
// Kind this one's is too.
type DatabaseProgramRefusal struct {
	Kind  string `json:"kind,omitempty"`
	Error string `json:"error"`
}
