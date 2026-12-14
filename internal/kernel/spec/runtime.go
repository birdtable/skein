package spec

// The runtime's port: one agent CLI,
// what a start hands it, the sessions it names, and the optional interfaces
// a runtime has where it keeps something in a file of its own. A copy of
// internal/runtime's, which the next ticket aliases to these.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"uuid"
)

// A Runtime is one agent CLI.
type Runtime interface {
	// Name is the value of skein.toml's runtime that picks it: "claude".
	Name() string
	// Detect is the binary and its version. One that cannot be read is an
	// error, never absent.
	Detect(ctx context.Context) (Info, error)
	// Caps is what the runtime can do: a skein feature it lacks is switched
	// off, and says so.
	Caps() CapabilitySet

	// Start and Resume are command lines. A launcher runs them.
	Start(s StartSpec) (Command, error)
	Resume(ref SessionRef, s StartSpec) (Command, error)

	// StandDown asks the session to save its work and stop. It never
	// types.
	StandDown(ctx context.Context, ref SessionRef, nonce string) error

	// Sessions are the runtime's own records, for when the hooks are silent.
	// An unreadable record is kept as unread (R5).
	Sessions(ctx context.Context) ([]SessionRead, error)
}

// A Claimer is a runtime that reads its own command lines:
// Program is its program's base name, whose lines the process table reads,
// and Claim is the session id and the name one line opens, "" for each it
// does not. A hand-run resume in another launcher, or under a config home
// skein does not read, writes no record skein sees, but its line says it.
type Claimer interface { //nolint:iface // port: implemented and asserted outside this package
	Program() string
	Claim(argv []string) (session, name string)
}

// A Transcripter is a runtime that says where a session's transcript is
// and what skein has read of it, for the record's transcript_path and
// transcript_digest (12.2 sessions): the path, and a digest of the bytes up
// to where the index's checkpoint stands, so a file that has grown since
// still matches what was read. A session with no transcript is
// ErrNoTranscript; one that could not be looked for is another error.
type Transcripter interface { //nolint:iface // a runtime's ability, asked of it by type, as Claimer is
	Transcript(ctx context.Context, session string) (TranscriptAt, error)
}

// TranscriptAt is a session's transcript: its path, how many of its bytes
// the index has read (its checkpoint's offset, 0 when it has read none),
// and "sha256:" and the hex digest of those bytes.
type TranscriptAt struct {
	Path, Digest string
	Read         int64
}

// ErrNoTranscript is a session whose transcript is not there: looked for,
// and absent.
var ErrNoTranscript = errors.New("no transcript")

// A Truster is a runtime that keeps a folder's trust in a file of its own
// and can have it given: the runtime has no switch for it. Trust gives
// the trust of the repository dir is in, in the home labelled home, only
// where that repository is not trusted there already, and says which
// repository's root it trusted ("" when it did nothing). A runtime without it
// leaves trust to a person.
type Truster interface {
	Trust(ctx context.Context, home, dir string) (root string, err error)
}

// An AddedTruster is a runtime that asks about a folder it is handed as an
// added directory, and can have that folder trusted in its own file first, so
// a fresh start asks nothing. TrustAdded trusts the folder the runtime
// would look up for dir, in the home labelled home, only where no trust covers
// it already, and says which folder it trusted ("" when it did nothing). The
// folders are skein's own: the roster's add_dirs and the agent's scratch,
// never one an agent supplies.
//
// AddedTrustWrite names that write before it is made, for the plan (R1): the
// folder it would trust and the key and file, both "" where it would write
// nothing.
type AddedTruster interface {
	AddedTrustWrite(ctx context.Context, home, dir string) (key, write string)
	TrustAdded(ctx context.Context, home, dir string) (key string, err error)
}

// A Sizer says how large a session's transcript is, in bytes, preferring the
// home labelled label and else any home that holds it; false where none is
// found or it could not be looked for (R5). The plan says it on a move
// between accounts.
type Sizer interface {
	TranscriptSize(label, session string) (int64, bool)
}

// A Noter is a runtime that says what it is not known to do whole: a note for
// each capability it declares partial or off, and each gap no capability
// names, with its register row. The plan prints them for an agent of it.
type Noter interface { //nolint:iface // a runtime's ability, asked of it by type, as TrustNamer is
	Notes() []string
}

// A TrustNamer is a Truster that names the write a trust of root in the
// home labelled label makes, for the plan to say before it is made (R1):
// the key and the file, never a config home's folder, "" where it
// can't say.
type TrustNamer interface {
	TrustWrite(label, root string) string
}

// A TrustRefuser is a Truster that can say, before the write, why it would
// refuse to give the trust or record an acceptance in the home labelled home:
// "" where it can. The plan reads it, so it never promises a write the apply
// refuses.
type TrustRefuser interface {
	WriteRefusal(home string) string
}

// ErrNotRecorded is what an Accepter wraps when it writes nothing because it
// cannot vouch for the write: a home or a version it could not read, or a
// version whose key skein has not read. A start goes ahead without it, and
// says so.
var ErrNotRecorded = errors.New("not recorded")

// An Accepter is a runtime that keeps the acceptance of a permission mode's
// disclaimer in a file of its own, once per home, and can have it recorded.
// Accept records it for mode in the home labelled home, only where
// mode asks for one and that home has not made it, and says what it
// recorded ("" when it did nothing). A version of the runtime it has not read
// the key in is an error that says so, and nothing is written. A runtime
// without it leaves the acceptance to a person.
type Accepter interface {
	Accept(ctx context.Context, home, mode string) (recorded string, err error)
	// Unaccepted is, where the home has not made mode's acceptance, what
	// --apply does about it, ready to follow a sentence ("" where nothing is
	// missing or it cannot be told): it records it, or says why it does not.
	Unaccepted(ctx context.Context, home, mode string) string
}

// A MoveApprover is a runtime that holds a running session at a dialog when
// the machine's login moves to another account, and keeps a "don't ask
// again" answer for a move in its own file. ApproveMoves approves, in the
// home labelled home, every move between the accounts the home has known,
// before a start, and says how many; UnapprovedMoves is how many it would,
// for the plan (R1).
type MoveApprover interface { //nolint:iface // a port: the runtime fills it and plan calls it, outside spec
	ApproveMoves(ctx context.Context, home string) (approved int, err error)
	UnapprovedMoves(ctx context.Context, home string) int
}

// A KeyOwner is a runtime that owns the keys of its own block,
// [runtime.<name>] in a kind's or an agent's file (P12): the
// core never parses them. roster/read carries the block as TOML decoded it,
// unchecked, and the runtime says which keys it holds and checks them.
// It sits beside
// Runtime, as Truster does, rather than in it.
type KeyOwner interface {
	// OwnedKeys are the keys the block may hold, each with its type and,
	// where it is one of a few words, the words.
	OwnedKeys() []OwnedKey
	// CheckBlock is a finding for each key of block it can't take: a key it
	// does not own, a value of another type, a word outside the allowed
	// ones. A block it takes whole has none.
	CheckBlock(block map[string]any) []BlockFinding
}

// A KeyType is the type an owned key's value has, in TOML's words.
type KeyType string

// The types an owned key may have.
const (
	KeyString KeyType = "string"
	KeyBool   KeyType = "bool"
	KeyInt    KeyType = "int"
	KeyList   KeyType = "list of strings"
)

// An OwnedKey is one key of a runtime's block. Allowed are the words a
// string key may hold, nil for any.
type OwnedKey struct {
	Name    string
	Type    KeyType
	Allowed []string
}

// A BlockFinding is one key of a runtime's block the runtime can't take,
// and what it expected there.
type BlockFinding struct {
	Key, Expected string
}

func (f BlockFinding) String() string { return f.Key + ": " + f.Expected }

// CheckOwned checks block against keys, in key order: the check a runtime's
// CheckBlock makes over its OwnedKeys, which it may add to.
func CheckOwned(keys []OwnedKey, block map[string]any) []BlockFinding {
	var out []BlockFinding
	names := make([]string, 0, len(block))
	for k := range block {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, name := range names {
		i := slices.IndexFunc(keys, func(k OwnedKey) bool { return k.Name == name })
		if i < 0 {
			owned := make([]string, len(keys))
			for j, k := range keys {
				owned[j] = k.Name
			}
			out = append(out, BlockFinding{Key: name, Expected: "no such key; the block holds " + strings.Join(owned, ", ")})
			continue
		}
		if why := keys[i].takes(block[name]); why != "" {
			out = append(out, BlockFinding{Key: name, Expected: why})
		}
	}
	return out
}

// takes is "" when v is a value k holds, and else what k expected.
func (k OwnedKey) takes(v any) string {
	ok := false
	switch k.Type {
	case KeyString:
		s, is := v.(string)
		if is && len(k.Allowed) > 0 && !slices.Contains(k.Allowed, s) {
			return fmt.Sprintf("%q is not one of %s", s, strings.Join(k.Allowed, ", "))
		}
		ok = is
	case KeyBool:
		_, ok = v.(bool)
	case KeyInt:
		_, ok = v.(int64)
	case KeyList:
		vs, is := v.([]any)
		ok = is && !slices.ContainsFunc(vs, func(e any) bool { _, s := e.(string); return !s })
	}
	if !ok {
		return "a " + string(k.Type)
	}
	return ""
}

// Info is a runtime's binary as Detect found it.
type Info struct {
	Path, Version string
}

// StartSpec is what a runtime needs to build a start: one roster entry, its
// folder resolved and its session id minted.
type StartSpec struct {
	Project, Agent, StartID string // SKEIN_PROJECT, SKEIN_AGENT, SKEIN_START_ID
	SessionID               string // minted by skein where the runtime takes one
	Dir, Name, Prompt       string
	Model, Effort           string
	Context                 int // compacts at this many tokens
	RemoteControl           bool
	// Chrome is Claude in Chrome on or off, nil for the runtime's own.
	Chrome              *bool
	PluginDir, Settings string // skein's plugin and the launch's settings
	// Plugins are each level's plugins, after skein's own.
	Plugins []string
	// AddDirs are the folders beyond the worktree.
	AddDirs []string
	// Tmp is the agent's own temp folder, which its runtime passes as TMPDIR, TMP and TEMP: "" leaves
	// the machine's.
	Tmp string
	// Mode is the permission mode, bypassPermissions among them.
	Mode string
	// MCPConfig is the agent's one MCP file, passed with the runtime's
	// strict switch so no other server reaches it. "" is
	// unset: the runtime's own servers.
	MCPConfig string
	// MCPBeside passes MCPConfig without the strict switch: its servers
	// beside the runtime's own (mcp_strict = false).
	MCPBeside bool
	// Kind and Config ride in the environment: the agent's kind, which the
	// job slot reads, and its effective config's hash.
	Kind, Config string
	// Roster is the project's skein.toml, as SKEIN_ROSTER: the session's
	// hooks read the roster there, since the registry is a row of the Engine's
	// database and a hook at a session's start never asks the Engine (R9).
	Roster string
	// Home, Account and AccountBy ride in the environment as SKEIN_HOME,
	// SKEIN_ACCOUNT and SKEIN_ACCOUNT_BY, for the SessionStart hook to write
	// into the binding: the home's label, the account's label ("" when
	// unread) and "command" or "roster".
	Home, Account, AccountBy string
	Inbound                  string // "accept", "hold" or "refuse". Ignored without the messaging capability
	Headless                 bool   // a throwaway kind run in print mode
	// ConfigDir is the Claude config home the agent runs in, for the
	// account the roster gives it: "" is the default home.
	ConfigDir string
	// Wake is the notes held for an agent woken by a message: its
	// first prompt, after Prompt on a start and alone on a resume, since a
	// note written before the session started never reaches its hook.
	Wake string
	// WakeMark is the inbox line Wake's notes run to, 0 for none: the
	// session's hook delivers at its bind only the notes past it.
	WakeMark int
	// PastAccountDialog is a resume past the runtime's dialog on a session
	// another account wrote, through the runtime's own switch that keeps it
	// shut (account_dialog = resume): no dialog stands between the session
	// and its brief.
	PastAccountDialog bool
}

// SessionRef is one session of a runtime, as its records and the agent's
// binding name it.
type SessionRef struct {
	Runtime, ID, Transcript string
	PID                     int
	PIDStart                string
}

// EnvCores is the cores a run may use, for a runner that sizes its own
// workers (a test runner's, a browser suite's, a gate's concurrency): a
// job's cores inside skein job, SessionCores in every session skein starts,
// and unset in a job that names no cores, which leaves the run its own
// choice. skein reads it nowhere: it is the run's to read.
const EnvCores = "SKEIN_CORES"

// SessionCores is EnvCores in a session, outside any job: a few, since many
// sessions run at once and the machine's cores are its jobs'.
const SessionCores = 2

// EnvCarried is the variable a start passes StartSpec.WakeMark in.
const EnvCarried = "SKEIN_INBOX_CARRIED"

// EnvCache is the variable a start passes the agent's tools' caches folder
// in (lifecycle.AgentFolders): a repo points a linter's or a compiler's cache
// there, and no install or rebuild of the worktree clears it.
const EnvCache = "SKEIN_CACHE_DIR"

// Env is the environment every session skein starts carries, so its hooks
// and its binding name it.
func Env(s StartSpec) map[string]string {
	env := map[string]string{"SKEIN_PROJECT": s.Project, "SKEIN_AGENT": s.Agent}
	if s.StartID != "" {
		env["SKEIN_START_ID"] = s.StartID
	}
	if s.Roster != "" {
		env["SKEIN_ROSTER"] = s.Roster
	}
	if s.Kind != "" {
		env["SKEIN_KIND"] = s.Kind
	}
	if s.Config != "" {
		env["SKEIN_CONFIG"] = s.Config
	}
	if s.Home != "" {
		env["SKEIN_HOME"] = s.Home
	}
	if s.Account != "" {
		env["SKEIN_ACCOUNT"] = s.Account
	}
	if s.AccountBy != "" {
		env["SKEIN_ACCOUNT_BY"] = s.AccountBy
	}
	if s.ConfigDir != "" {
		env[ConfigDirVar] = s.ConfigDir
	}
	if s.Wake != "" && s.WakeMark > 0 {
		env[EnvCarried] = strconv.Itoa(s.WakeMark)
	}
	return env
}

// RemoteName is the name a session shows under Remote Control, such as on
// the operator's phone, where a list of bare agent names cannot say which
// project's "builder-2" is which: "<project> · <agent>".
func RemoteName(project, agent string) string { return project + " · " + agent }

// RemoteControlCommand is what is typed into a running session to link it to
// Remote Control again, after a switch of account dropped the link: the
// slash command with the name its start passed as --remote-control=, so the
// phone lists it under the same name, never a bare /remote-control.
func RemoteControlCommand(project, agent string) string {
	return "/remote-control " + RemoteName(project, agent)
}

// RemotePanelOpen is whether screen, what a session's pane shows, is Claude
// Code's Remote Control panel, which /remote-control opens on a session
// already linked: "Disconnect this session", "Show QR code" and "Continue".
// The panel takes every key until it closes, and Enter takes its default,
// Continue; skein presses Enter and never moves to Disconnect.
func RemotePanelOpen(screen string) bool {
	return strings.Contains(screen, "Disconnect this session") && strings.Contains(screen, "Continue")
}

// NewSessionID is a random UUID, version 4, as Claude's --session-id takes:
// the standard library's (A-18), lowercase 8-4-4-4-12 as before. Its error
// is always nil; the callers' signature is kept.
func NewSessionID() (string, error) { return uuid.NewV4().String(), nil }
