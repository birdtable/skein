package spec

// What a runtime's transcripts say, as values, and the reader that gives
// them (P12): the view and the report name these, never
// the runtime's parser, and cmd/skein hands the reader in.

import (
	"context"
	"fmt"
	"sync"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
)

// TranscriptTokens are the four counts of a turn's usage.
type TranscriptTokens struct {
	Input, Output, CacheRead, CacheWrite int64
}

// Add is t plus u.
func (t *TranscriptTokens) Add(u TranscriptTokens) {
	t.Input += u.Input
	t.Output += u.Output
	t.CacheRead += u.CacheRead
	t.CacheWrite += u.CacheWrite
}

// A TranscriptMinute is what one minute of a session held.
type TranscriptMinute struct {
	// Turns are the prompts that start a turn, Replies the main thread's
	// assistant replies (each once, however many lines it spans), Tools
	// the tool calls: Replies and Tools are the heartbeat's beats.
	Turns, Replies, Tools, Errors int
	Tokens                        TranscriptTokens
	// Context is the context size at the minute's last assistant reply, 0
	// with HasContext false when no reply landed in it.
	Context    int64
	HasContext bool
}

// A TranscriptStep is one tool call. OK and Millis are nil until its result
// is read.
type TranscriptStep struct {
	ID     string
	At     time.Time
	Tool   string
	Target string
	OK     *bool
	Millis *int64
}

// A TranscriptSpan is where in the file a line sits, newline and all: where
// a checkpoint finds a message's text again rather than hold it.
type TranscriptSpan struct{ At, N int64 }

// TranscriptSent is a SendMessage call: to whom, and what. Text is "" for a
// send a resumed parser read before its checkpoint: the reader's SentText
// reads it.
type TranscriptSent struct {
	At   time.Time
	To   string
	Text string
	// Key is the digest of the text with each run of white space one
	// space: what the join matches a send to its arrival by. It is
	// "" for no text.
	Key     string
	Summary string // the sender's own label, never what the receiver saw
	// OK is the tool's result: false when the call failed, nil unread.
	OK *bool
	// MsgID is the id the result gave the message, which the receiver's
	// arrival names: the send-to-arrival join, exact where both ends hold it.
	MsgID string
	Src   TranscriptSpan // its line, the parser's
	Use   string         // the tool_use id that sent it, the parser's
}

// TranscriptReceived is a cross-session message: from a prompt's origin, or
// a message queued mid-turn, or failing both the prompt's wrapper. Text is
// "" for one a resumed parser read before its checkpoint, as for a send.
type TranscriptReceived struct {
	At   time.Time
	From string
	Text string
	Key  string // as a send's
	// MsgID is the id the sender's SendMessage result names, "" for an
	// arrival read off the wrapper alone.
	MsgID string
	Src   TranscriptSpan // its line, the parser's
}

// TranscriptMCP is one hour's calls of one MCP tool.
type TranscriptMCP struct {
	Hour         time.Time
	Server, Tool string
	Calls        int
	Errors       int
	Last         time.Time
}

// The kinds of background work a transcript names.
const (
	BackgroundShell    = "shell"
	BackgroundMonitor  = "monitor"
	BackgroundWorkflow = "workflow"
	BackgroundSubagent = "subagent"
)

// TranscriptBackground is a shell, a monitor, a workflow or a subagent the
// session launched.
type TranscriptBackground struct {
	ID     string // the task id the result named, "" when none
	Kind   string // shell, monitor, workflow, subagent
	What   string
	Start  time.Time
	End    *time.Time
	Status string // launched, running, completed, failed, or what a notification said
	Tokens *int64
	// Async is a launch that returned at once and runs on.
	Async bool
	Use   string // the tool_use id that started it, the parser's
	Sess  string // its session: the main thread's, which names no agent
	Off   int64  // the line that started it, the parser's
}

// A TranscriptFile is what one transcript held, as far as it was read.
type TranscriptFile struct {
	Path, SessionID, Cwd, Model string
	First, Last                 time.Time
	// Lines are the lines read, Torn the ones that did not parse, Long the
	// ones skipped for their length.
	Lines, Torn, Long int
	// Dropped is what an index at its bound could not hold.
	Dropped     int
	Minutes     map[int64]*TranscriptMinute // by Unix minute
	Steps       []TranscriptStep            // the newest ones, oldest first
	Sent        []TranscriptSent
	Received    []TranscriptReceived
	Compactions []time.Time
	Starts      []time.Time // a session start or a resume, by the first line after a gap
	MCP         []TranscriptMCP
	Background  []TranscriptBackground
	// Open is the tool call in flight at the file's end, nil for none.
	Open *TranscriptStep
	// LastText is the session's last assistant text, cut to the reader's
	// bound: a throwaway's answer.
	LastText string
	LastSrc  TranscriptSpan // its line, the parser's
	// Mode is the permission mode on the session's newest prompt line,
	// ModeAt when that line was written: "" when no line carried one. A
	// session started outside skein says its mode nowhere else.
	Mode   string
	ModeAt time.Time
}

// Context is the context size at the last reply at or before t, and false
// when none was read.
func (f *TranscriptFile) Context(t time.Time) (int64, bool) {
	best, at, found := int64(0), int64(0), false
	limit := t.Unix() / 60
	for m, v := range f.Minutes {
		if v.HasContext && m <= limit && (!found || m > at) {
			best, at, found = v.Context, m, true
		}
	}
	return best, found
}

// A TranscriptTail is what a transcript's last lines say, read from its end
// back, as a parser reading the whole file would say it: the time of its
// last line, the context at its last main-thread reply, and the permission
// mode on its newest prompt line.
type TranscriptTail struct {
	Last       time.Time
	Context    int64
	HasContext bool
	// Usage is the last reply's four token counts, read from the line its
	// Context is read from; HasUsage is false where no reply was read.
	Usage    TranscriptUsage
	HasUsage bool
	Mode     string
	// Done is whether the tail holds the whole answer: every value asked
	// for was found, or the file was read back to its start. It is false
	// when the read stopped at the reader's bound first.
	Done bool
	// Read is how many bytes were read.
	Read int64
}

// A TranscriptReading is the context one main-thread reply held, and when.
type TranscriptReading struct {
	At      time.Time
	Context int64
}

// A TranscriptUsage is one reply's token counts, as its usage gives them:
// the input, the output, the cache read and the cache written.
type TranscriptUsage struct {
	Input, Output, CacheRead, CacheWrite int64
}

// A RefusedCall is a call the runtime refused: the tool, the rule's name, ""
// where the runtime named none, and when. It holds nothing of the call.
type RefusedCall struct {
	Tool string    `json:"tool"`
	Rule string    `json:"rule,omitempty"`
	At   time.Time `json:"at"`
}

// A TranscriptStore keeps what parsers read between processes, so a
// transcript a process read is read on from where it stopped by the next.
// Resume is where the store stopped reading the file, the
// parser's state there and the rows before it, false when it holds nothing
// to go on from; Note queues what a parser read since, with no I/O, for the
// store's owner to write in one round; Refused is whether the store refused
// a note of the file since it last said so, and the parser starts again from
// Resume. All fail open: a store that can't be read or written leaves
// the file to be parsed, as it was before the index.
type TranscriptStore interface {
	Resume(ctx context.Context, id transcriptfact.FileID) (transcriptfact.Held, bool, error)
	Note(id transcriptfact.FileID, path string, from, to int64, state []byte, f transcriptfact.Facts)
	Refused(id transcriptfact.FileID) bool
}

// A TranscriptCache holds each transcript's parser, so a file is read once
// and a file that grows is read from where it stopped.
type TranscriptCache interface {
	// Read is the transcript at path as far as it is written now.
	Read(path string) (*TranscriptFile, error)
	// Parsed is how many transcript bytes the cache has parsed.
	Parsed() int64
}

// A TranscriptFeed gives a store what each transcript gained. Of a file it
// keeps what it needs to read on, and nothing its store was given: who wants
// a transcript's steps, messages or minutes asks a TranscriptCache or the store.
type TranscriptFeed interface {
	// Feed reads the transcript at path as far as it is written now.
	Feed(path string) error
	// Parsed is how many transcript bytes the feed has parsed.
	Parsed() int64
	// Bytes is about how much memory what the feed keeps takes.
	Bytes() int64
	// At is where a checkpoint of the transcript at path made now would
	// have it read on, false where the feed keeps nothing of it.
	At(path string) (int64, bool)
	// Drop lets go of what the feed keeps of the transcript at path: given
	// it again, the feed goes on from where its store holds it.
	Drop(path string)
}

// A TranscriptReader is what the view and the report call of the runtime's
// transcripts: cmd/skein hands it in, so neither names the runtime.
type TranscriptReader interface {
	// NewCache is an empty cache, resuming from store and noting in it what
	// it reads where store is not nil.
	NewCache(store TranscriptStore) TranscriptCache
	// NewFeed is a feed into store that has read nothing yet.
	NewFeed(store TranscriptStore) TranscriptFeed
	// ReadTail reads the transcript at path from its end back, for the last
	// line's time and the last reply's context, and with mode the newest
	// permission mode too.
	ReadTail(path string, mode bool) (TranscriptTail, error)
	// ReadReplies reads the transcript at path from its end back, for the
	// context each main-thread reply held, newest first, until stop says
	// enough of a reply, that one included, or the reader's bound.
	ReadReplies(path string, stop func(TranscriptReading) bool) ([]TranscriptReading, error)
	// LastRefusal is the call the transcript at path ends on where a
	// permission rule or the auto mode classifier refused it, read from its
	// end back: false where its newest call's result says anything else, or
	// none is within the reader's bound.
	LastRefusal(path string) (RefusedCall, bool, error)
	// ContextOf is q's agent's context at at, from its transcripts under
	// homes: the one written last in its folders and its session's own.
	ContextOf(homes []string, q ContextAsk, at time.Time) ContextReading
	// SentText and ReceivedText are a message's text, read from its line in
	// the transcript again where f does not hold it: false when the line no
	// longer gives it, unread, never "" (R5).
	SentText(f *TranscriptFile, s TranscriptSent) (string, bool)
	ReceivedText(f *TranscriptFile, r TranscriptReceived) (string, bool)
	// Dir is the folder a config home at home keeps cwd's transcripts in.
	Dir(home, cwd string) string
	// CheckpointVersion is the format of the parser's checkpoints, and
	// MaxSteps and MaxMessages the windows a file holds, which the index is
	// opened with.
	CheckpointVersion() int
	MaxSteps() int
	MaxMessages() int
	// FileID is the file at path as a TranscriptStore keys it: its device
	// and inode, read from the open file, and its size. A file that is not
	// there is an error that is fs.ErrNotExist.
	FileID(path string) (transcriptfact.FileID, error)
	// Identify is FileID with the file's head digested, as a store tells a
	// file from another written since at its inode: it reads the head too.
	Identify(path string) (transcriptfact.FileID, error)
	// List is the transcripts in every folder of dirs: the sessions' own and,
	// apart, their subagents', each sorted by path. A folder that resolves to
	// one already listed is listed once, one that is not there holds none,
	// and one that will not list is the error, joined, beside every file
	// that did.
	List(dirs []string) (main, subs []TranscriptEntry, err error)
	// Stat is the file or folder at path as a listing gives it, its time
	// and size, in one look at it and with nothing read: what tells a
	// caller that keeps a listing which folder to list again. A path that
	// is not there is an error that is fs.ErrNotExist.
	Stat(path string) (TranscriptEntry, error)
	// CleanupDays is cleanupPeriodDays in the settings of the config home at
	// home: how many days the runtime keeps a transcript, its default where
	// the settings do not say.
	CleanupDays(home string) int
	// Folders are the folders an agent working in dir keeps its transcripts
	// in, under each config home in homes, and the folder of transcript, its
	// binding's, where that is not "".
	Folders(homes []string, dir, transcript string) []string
	// Mode is the permission mode session was last seen in, read off its own
	// transcript in dirs; unread says why it is "", never a guess.
	Mode(dirs []string, session string) (mode, unread string)
}

// A TranscriptEntry is one transcript file a folder listing found: its
// path, when it last changed and its size.
type TranscriptEntry struct {
	Path string
	Mod  time.Time
	Size int64
}

// SessionFiles is what the view calls of the runtime's session list and
// files beside its transcripts: cmd/skein hands it in, as it does a
// TranscriptReader.
type SessionFiles interface {
	// EnvHome is the home this process's environment names, the default
	// one under home, the person's home folder skein read at its start.
	EnvHome(home string) (Home, error)
	// HomesOf are the homes of found that read, and why each other did not.
	HomesOf(found []ConfigHome) (homes []Home, unread []string)
	// Lister is the session list of homes, behind a cache of ttl that many
	// callers share. It reads the runtime's list as it is, unrecorded: the
	// view changes nothing.
	Lister(alive Liveness, homes func() []Home, ttl time.Duration) func(context.Context) SessionListing
	// Records are the session records in the folder dir, one read per file.
	Records(ctx context.Context, dir string) ([]SessionRead, error)
	// Untrusted is the repository root of dir no home trusts, "" when one
	// does or it can't be told.
	Untrusted(ctx context.Context, git Git, homes []Home, dir string) string
}

var (
	transcriptsMu sync.Mutex
	transcripts   TranscriptReader
	sessionFiles  SessionFiles
)

// RegisterTranscripts wires r as the build's transcript reader and returns a
// function that puts back what was wired before, for a test's cleanup. A
// build wires once.
func RegisterTranscripts(r TranscriptReader) (restore func()) {
	transcriptsMu.Lock()
	defer transcriptsMu.Unlock()
	prev := transcripts
	transcripts = r
	return func() {
		transcriptsMu.Lock()
		defer transcriptsMu.Unlock()
		transcripts = prev
	}
}

// WiredTranscripts is the reader the build wired, or ErrNotRegistered naming
// it.
func WiredTranscripts() (TranscriptReader, error) {
	transcriptsMu.Lock()
	defer transcriptsMu.Unlock()
	if transcripts == nil {
		return nil, fmt.Errorf("the transcript reader: %w", ErrNotRegistered)
	}
	return transcripts, nil
}

// RegisterSessionFiles wires f as the build's session files and returns a
// function that puts back what was wired before, for a test's cleanup. A
// build wires once.
func RegisterSessionFiles(f SessionFiles) (restore func()) {
	transcriptsMu.Lock()
	defer transcriptsMu.Unlock()
	prev := sessionFiles
	sessionFiles = f
	return func() {
		transcriptsMu.Lock()
		defer transcriptsMu.Unlock()
		sessionFiles = prev
	}
}

// WiredSessionFiles is what the build wired, or ErrNotRegistered naming it.
func WiredSessionFiles() (SessionFiles, error) {
	transcriptsMu.Lock()
	defer transcriptsMu.Unlock()
	if sessionFiles == nil {
		return nil, fmt.Errorf("the session files: %w", ErrNotRegistered)
	}
	return sessionFiles, nil
}
