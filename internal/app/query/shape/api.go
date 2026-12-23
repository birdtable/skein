// Package api is the view's data contract: the JSON the one view server
// serves, as Go types. It holds the shapes, how they encode, and
// the routes, and reads nothing itself: each field says which reader fills
// it.
//
// Two rules hold every shape:
//   - a number that could not be read is null, never 0. Its field is a
//     pointer, and the thing that holds it says why in Unread.
//   - every value that came from a reader names its Source, so the page can
//     say where a figure came from, and a period with no source is a gap.
package api

import "time"

// Schema is the version of every shape here, and every answer the server
// gives carries it, an event and an Error included. The rules for changing
// are these: a field added, or a value added to an
// enumeration a reader is told to tolerate, keeps it; a field removed,
// renamed or retyped, or a meaning changed, raises it.
const Schema = 1

// Prefix is where every route of the contract is served: its version is in
// the path, so a reader that asks for a shape names the version it reads.
// The paths under /api but not under Prefix are no route: the server answers
// them with an Error that names the route under Prefix.
const Prefix = "/api/v1"

// The routes, on the one loopback server. Every one is GET, and the
// server refuses every other method. The health probe and the pages are
// outside Prefix: neither is a shape of the contract.
const (
	RouteHealth    = "/healthz"                             // Health
	RouteProjects  = Prefix + "/projects"                   // Home
	RouteRegistry  = Prefix + "/registry"                   // Registry
	RouteSnapshot  = Prefix + "/p/{project}/snapshot"       // Snapshot; ?at=RFC 3339, default now
	RouteAgent     = Prefix + "/p/{project}/agents/{agent}" // AgentDetail; ?from=&to=
	RouteHistory   = Prefix + "/p/{project}/history"        // History; ?from=&to=&bucket=minute|hour|day
	RouteRelations = Prefix + "/p/{project}/relations"      // Relations; ?agent=&from=&to=
	RouteActivity  = Prefix + "/p/{project}/activity"       // Activity; ?from=&to=
	RouteTimeline  = Prefix + "/p/{project}/timeline"       // Timeline; ?from=&to=
	RouteSamples   = Prefix + "/p/{project}/samples"        // Samples; ?from=&to=&points=
	RouteCapacity  = Prefix + "/capacity"                   // Capacity; ?profile=, else machine.toml's first
	RouteEvents    = Prefix + "/events"                     // server-sent events: Change, one per line
	RouteProject   = "/p/{project}/"                        // the page for one project
	RouteHome      = "/"                                    // the page for the machine
)

// Source is where a value came from.
type Source string

// The sources, one per kind of reader a value can come from.
const (
	FromHook       Source = "hook"       // the runtime's hook events, as skein-engine keeps them
	FromTranscript Source = "transcript" // the runtime's transcripts
	FromList       Source = "list"       // Claude's own session list, claude agents --json
	FromRecord     Source = "record"     // the runtime's live session records
	FromProc       Source = "proc"       // the process table
	FromGit        Source = "git"        // a worktree's state, a team run log on main
	FromAccounts   Source = "accounts"   // the account switcher's own report (cswap)
	FromRegistry   Source = "registry"   // the project registry
	FromRoster     Source = "roster"     // skein.toml and its role cards
	FromRunLog     Source = "runlog"     // skein's own ledger and assignments
	FromLauncher   Source = "launcher"   // a launcher's handle: tmux, Superset
	FromMachine    Source = "machine"    // the OS: memory pressure, swap, cores
)

// Health is what a reader says of itself: its schema and version.
type Health struct {
	Name    string `json:"name"` // "skein"
	Version string `json:"version"`
	Schema  int    `json:"schema"`
}

// Unread is something a reader could not read, and why. It is said, never
// dropped and never counted as 0.
type Unread struct {
	What   string `json:"what"`
	Source Source `json:"source"`
	Why    string `json:"why"`
}

// Home is /api/v1/projects: every known project and the machine they share.
type Home struct {
	Schema   int       `json:"schema"`
	At       time.Time `json:"at"`
	Machine  Machine   `json:"machine"`
	Accounts []Account `json:"accounts"`
	// SwitchPct is the share of an account's binding window at which the
	// switcher moves to the next, null when its settings were not read.
	SwitchPct *float64         `json:"switchPct"`
	Projects  []ProjectSummary `json:"projects"`
	// NeedsYou is every project's, merged and newest first.
	NeedsYou []NeedsYou `json:"needsYou"`
	Unread   []Unread   `json:"unread"`
}

// Registry is /api/v1/registry: the projects on the machine as the registry
// names them, from that one small file and nothing else, so the home names
// them at once while /api/v1/projects reads (spec v48, Home loading).
type Registry struct {
	Schema   int          `json:"schema"`
	Projects []Registered `json:"projects"`
	// Machine is what the home's strip draws, read with the registry, so
	// the first paint holds the boxes the answer fills and nothing moves.
	Machine Layout `json:"machine"`
	// Unread is the registry itself when it could not be read: the Engine
	// that keeps it does not answer. Never an empty list that reads as none.
	Unread []Unread `json:"unread"`
}

// Layout is the home's strip before its figures are read: the cards it
// draws, whether the running count has a cap's meter, machine.toml as read,
// and the accounts by name. Each is read at once; the counts are Home's.
type Layout struct {
	Cap        *int     `json:"cap"`
	Config     string   `json:"config"`
	ConfigFile string   `json:"configFile"`
	Memory     bool     `json:"memory"` // the machine serves its memory in use
	CPU        bool     `json:"cpu"`    // and its CPU load
	Accounts   []string `json:"accounts"`
}

// Registered is one project the registry names.
type Registered struct {
	Name   string `json:"name"`
	Path   string `json:"path"`   // the page: /p/<name>/
	Status string `json:"status"` // ok, missing, renamed, unregistered
}

// ProjectSummary is one project on the home page.
type ProjectSummary struct {
	Name   string `json:"name"`
	Path   string `json:"path"`   // the page: /p/<name>/
	Status string `json:"status"` // ok, missing, renamed, unregistered
	Phase  *Phase `json:"phase"`
	// Running and Total are agents running and declared.
	Running int `json:"running"`
	Total   int `json:"total"`
	// NeedsYou is the count line's (contract.Tally): the agents that need a
	// person, and the Engine where it is down. Home's list may be longer, by an
	// agent's second need and by the notices item.
	NeedsYou int `json:"needsYou"`
	Failed   int `json:"failed"` // stopped unexpectedly
	// Unread is the declared agents whose state was not read: in none of the
	// counts above, and never off (R5). Null where its roster was not read.
	Unread *int `json:"unread"`
	// Queued and Off are the declared agents waiting to start, and those
	// stopped, held or never started. Null where its roster was not read.
	Queued *int `json:"queued"`
	Off    *int `json:"off"`
	// Heartbeat is turns a minute across the project, the last 30 minutes.
	Heartbeat *float64 `json:"heartbeat"`
	// TokensToday is input plus output across the project since local midnight.
	TokensToday  *int64     `json:"tokensToday"`
	LastActivity *time.Time `json:"lastActivity"`
	Accounts     []string   `json:"accounts"` // the accounts its sessions run on
	Resources    *Usage     `json:"resources"`
	// Working is the agents taking turns now, null where nothing said.
	Working *int `json:"working"`
	// Turns is turns a minute across the project, the last 30 minutes,
	// oldest first: the line behind Heartbeat. Null when not read.
	Turns []int `json:"turns"`
}

// Phase is the project's phase, as its phase file says.
type Phase struct {
	Name string `json:"name"`
	// Since is when the phase began, as the phase file says: null when it
	// says nothing, or nothing that reads as a date.
	Since  *time.Time `json:"since"`
	Source Source     `json:"source"`
	// ReadAt is set only when the latest read failed: the phase is the
	// last good read's, from then.
	ReadAt *time.Time `json:"read_at,omitempty"`
}

// What Machine.Config says of machine.toml.
const (
	ConfigRead   = "read"
	ConfigNone   = "none"
	ConfigUnread = "unread"
)

// Machine is the strip along the top of home: the machine's cap and what
// runs against it, memory pressure, and the per-machine resources.
type Machine struct {
	Running int  `json:"running"`
	Cap     *int `json:"cap"` // machine.toml's cap, null when there is none
	// Config is machine.toml as read: read; none where the machine has none
	// and skein takes its defaults, which is nothing wrong; or unread where
	// it does not read, with its reason in the answer's unread (spec v48).
	Config string `json:"config"`
	// ConfigFile is where machine.toml is, or would be, written from ~.
	ConfigFile string `json:"configFile"`
	// Pressure is normal, elevated or high, as the OS reports it, and
	// unread where it did not.
	Pressure  string   `json:"pressure"`
	RAMBytes  int64    `json:"ramBytes"`
	Cores     int      `json:"cores"`
	UsedBytes *int64   `json:"usedBytes"`
	SwapBytes *int64   `json:"swapBytes"`
	CPUPct    *float64 `json:"cpuPct"`
	// Rest is everything not in a skein tree, from the OS's own totals.
	Rest *Usage `json:"rest"`
	// CPUSeries is the CPU the served projects' trees used, a percent of one
	// core summed, at evenly spaced samples over the last hour, oldest first.
	CPUSeries []float64 `json:"cpuSeries"`
	// UnreadSlots are the held heavy-job slots whose holder could not be
	// read: whose run it is and whether it stalls are unread, so none is a
	// Needs you item. [] for none, never null (#396).
	UnreadSlots []UnreadSlot `json:"unreadSlots"`
	Source      Source       `json:"source"`
}

// UnreadSlot is a held slot whose holder could not be read, and why.
type UnreadSlot struct {
	Queue string `json:"queue"`
	Slot  int    `json:"slot"`
	Why   string `json:"why"`
}

// Account is one account the sessions run on, as the account switcher's own
// files hold it, read and never written.
type Account struct {
	Name string `json:"name"` // the alias a person gave it, or its email
	// SessionPct and WeekPct are the share of the 5-hour and weekly limits
	// used: null when not read, never 0.
	SessionPct   *float64   `json:"sessionPct"`
	WeekPct      *float64   `json:"weekPct"`
	SessionReset *time.Time `json:"sessionReset"`
	WeekReset    *time.Time `json:"weekReset"`
	// ReadAt is when the switcher last read this account's usage: a share
	// is as old as this.
	ReadAt *time.Time `json:"readAt"`
	Active bool       `json:"active"`
	Source Source     `json:"source"`
	// Scoped are the account's model-scoped weekly windows, in the order
	// the switcher gives them: [] for none, never null. ScopedUnread is why
	// they could not be read, null when they were.
	Scoped       []ScopedWindow `json:"scoped"`
	ScopedUnread *string        `json:"scopedUnread"`
	// Binds is the name of the one scoped window that binds a start on this
	// account, null until the binding rule sets it: reserved, and
	// null on every account today, so the page hides its line.
	Binds *string `json:"binds"`
}

// A ScopedWindow is one model-scoped weekly window of an account, by the
// name the switcher gives it: its share and reset null when not read,
// never 0 (R5). Which model it is for is the project's to say.
type ScopedWindow struct {
	Name  string     `json:"name"`
	Pct   *float64   `json:"pct"`
	Reset *time.Time `json:"reset"`
}

// NeedsYou is one thing waiting on a person.
type NeedsYou struct {
	Project string `json:"project"`
	Agent   string `json:"agent,omitempty"`
	// Kind is what a person can do: permission prompt, question, trust or
	// login, refused stand-down (state.NeedFor), or notices, the project's
	// notices to the operator not getting through (spec.FailingOf), which
	// names no agent, or stalled, a heavy-job slot held by a run that uses
	// no CPU time (spec.StalledSlot), named by its holder, which is "this
	// machine"'s and no project's where it is a pid, or guard at its limit,
	// a queued start only a person lifts (contract.PersonGuards), or engine
	// down, the project's, which names no agent. Nothing else is a need.
	Kind string `json:"kind"`
	// Since is when the need began, null when nothing said: never
	// the zero time.
	Since *time.Time `json:"since"`
	What  string     `json:"what"`
	// Headline is the need in a few words, as a list leads with it: "hub is
	// waiting on you", "claude:work at 93% of its 5 hours".
	Headline string `json:"headline"`
	// Title is who it is about as a person reads it: the agent's title, the
	// account's name, or "Your notices" for the notices to the operator.
	Title string `json:"title"`
	// Dirty and Unpushed are a stopped agent's unsaved work, null
	// when its worktree could not be read.
	Dirty    *int `json:"dirty,omitempty"`
	Unpushed *int `json:"unpushed,omitempty"`
}

// Snapshot is /api/v1/p/<project>/snapshot: the project at one moment, now or
// any point in history.
type Snapshot struct {
	Schema  int       `json:"schema"`
	Project string    `json:"project"`
	At      time.Time `json:"at"`
	Live    bool      `json:"live"`
	// Sources are where this moment came from: both, the spool only, or
	// transcripts only. Empty is a gap.
	Sources  []Source    `json:"sources"`
	Phase    *Phase      `json:"phase"`
	Teams    []Team      `json:"teams"`
	Agents   []Agent     `json:"agents"`
	Outside  []Outside   `json:"outside"`
	NeedsYou []NeedsYou  `json:"needsYou"`
	Events   []Event     `json:"events"` // the newest, for the feed
	MCP      []MCPServer `json:"mcp"`    // fleet-wide, the top servers
	Usage    *Usage      `json:"usage"`  // the project's resources
	Unread   []Unread    `json:"unread"`
}

// Team is one [teams.x].
type Team struct {
	Name  string  `json:"name"`
	Lead  string  `json:"lead,omitempty"`
	Share float64 `json:"share"`
}

// Agent is one agent in the formation: declared, a throwaway, or one of
// their subagents.
type Agent struct {
	Name string `json:"name"`
	// Title is the name a page shows, the roster's title for the agent,
	// null where it gives none: the page shows the name.
	Title     *string `json:"title"`
	Role      string  `json:"role"`
	Team      string  `json:"team,omitempty"`
	ReportsTo string  `json:"reportsTo"` // "operator" at the top
	// Kind is declared, throwaway or subagent. A throwaway names its
	// spawner, a subagent its parent.
	Kind    string `json:"kind"`
	Spawner string `json:"spawner,omitempty"`
	Parent  string `json:"parent,omitempty"`
	State   string `json:"state"` // one of the eleven, or unknown
	Why     string `json:"why,omitempty"`
	// StateSource is the runtime's reader that said the state, in the order
	// status reads them: hook, list or record. Null where no session spoke: the
	// ledger's word, a hold, a past moment, or unknown.
	StateSource *Source `json:"stateSource"`
	// Since is when the state began: when a running session's status was
	// last set, the hold's first queue line for a queued agent, and null
	// otherwise.
	Since   *time.Time `json:"since"`
	Desired string     `json:"desired,omitempty"` // "on demand" beside not started
	// HeldByLimit is true while an account's limit holds the agent's start
	// back: the page's one mark of it, a dot on the Accounts button. A limit
	// is never a Needs you item (state.NeedFor).
	HeldByLimit bool     `json:"heldByLimit,omitempty"`
	Annotate    []string `json:"annotate,omitempty"` // background, compacting, rate limit until 09:40
	// Responsibility is the roster's summary for the agent, or its kind's,
	// null where none is written: the page shows
	// "—", never a guess.
	Responsibility *string     `json:"responsibility"`
	Assignment     *Assignment `json:"assignment"`
	// Task is the line the agent works to now, in words: its assignment's
	// title, or its card's standing duty, null where none was read.
	Task   *string `json:"task"`
	Model  string  `json:"model,omitempty"`
	Effort string  `json:"effort,omitempty"`
	// Account is the label of the account the session runs on now (never an
	// email), and Home the label of the Claude config home it runs in:
	// null where neither is known.
	Account   *string  `json:"account"`
	Home      *string  `json:"home"`
	Context   *Context `json:"context"`
	Heartbeat *float64 `json:"heartbeat"` // turns a minute, the last 30 minutes
	// Doing is the call in flight: a tool use with no result yet, in a
	// working session, with nothing after it in the transcript.
	Doing *Doing `json:"doing"`
	// Last is the session's newest call while none is in flight, null
	// where the transcript holds none: the page says "last: Bash 4 min
	// ago", never a duration.
	Last  *Doing `json:"last"`
	Open  Open   `json:"open"`
	Usage *Usage `json:"usage"`
	// Git is the agent's worktree now: its branch, what is dirty and what
	// is unpushed, null where the folder could not be read.
	Git *Worktree `json:"git"`
	// Config is a running agent's config at its start against the roster
	// now: the hashes and the fields that changed, null
	// where the agent is not running or nothing recorded its start.
	Config *ConfigDrift `json:"config"`
	// Background is what runs beside the session at this moment, counted,
	// null when the hooks were not read.
	Background *BackgroundCount `json:"background"`
	// Work is every shell, monitor, workflow and subagent of the session's
	// day, running or done: the list behind Background.
	Work []Background `json:"work"`
	// ReadOnly is an agent that works with no worktree of its own, as a
	// throwaway reviewer or researcher does.
	ReadOnly bool    `json:"readOnly"`
	Session  *string `json:"session"` // the runtime's session id, null before it has one
	// StopsBy is when a throwaway is stopped if it has not stood down.
	StopsBy *time.Time `json:"stopsBy"`
	// Turns is turns a minute, the last 30 minutes, oldest first: the line
	// behind Heartbeat. Null when not read.
	Turns []int `json:"turns"`
	// Today is the session's tokens since local midnight.
	Today *TokenCount `json:"today"`
	// Annotations are the agent's annotations with their kind and their span:
	// a rate limit, compacting, a hook that fires nothing, a guard's refusal.
	Annotations []Annotation `json:"annotations"`
	Card        *RoleCard    `json:"card"`
	// Ports are the ports its tree listens on, null where not read.
	Ports []Port `json:"ports"`
	// DiskBytes is what its worktree wrote today, NetKBps its tree's network
	// now: null where not read.
	DiskBytes *int64   `json:"diskBytes"`
	NetKBps   *float64 `json:"netKBps"`
}

// Annotation is one of an agent's annotations: what kind, its few words for a
// badge, its sentence, and when it holds.
type Annotation struct {
	Kind  string     `json:"kind"` // rate, compact, hook, guard
	Short string     `json:"short"`
	Text  string     `json:"text"`
	From  time.Time  `json:"from"`
	To    *time.Time `json:"to"` // null while it still holds
}

// RoleCard is the role card an agent was briefed from: its name, where it
// can be read, and what the agent owns by it. The card's summary line is
// Responsibility.
type RoleCard struct {
	Name string  `json:"name"`
	URL  *string `json:"url"`
	Owns *string `json:"owns"`
}

// Port is one port an agent's tree listens on, and what listens.
type Port struct {
	Port string `json:"port"`
	What string `json:"what"`
}

// ConfigDrift is one agent's config drift.
type ConfigDrift struct {
	Started string `json:"started"`
	Now     string `json:"now"`
	Changed bool   `json:"changed"`
	// Fields are each changed field with what it takes: next compaction,
	// restart and resume, or restart fresh.
	Fields []string `json:"fields"`
	Unread string   `json:"unread,omitempty"`
}

// Worktree is one worktree's state, as git status says it.
type Worktree struct {
	Path     string `json:"path"`
	Branch   string `json:"branch"`
	Dirty    *int   `json:"dirty"`
	Unpushed *int   `json:"unpushed"` // null with no upstream to be ahead of
	Source   Source `json:"source"`
}

// BackgroundCount is how many of each kind of background work an agent has
// running: the counts behind the agent's panel and the list's column. The
// work itself is AgentDetail's Background.
type BackgroundCount struct {
	Shells    int    `json:"shells"`
	Monitors  int    `json:"monitors"`
	Workflows int    `json:"workflows"`
	Subagents int    `json:"subagents"`
	Source    Source `json:"source"`
}

// Assignment is what an agent was given, and who gave it.
type Assignment struct {
	Ticket string    `json:"ticket"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	// Via is skein assign, skein run, or a message with no assign behind it.
	Via    string `json:"via"`
	Branch string `json:"branch,omitempty"`
	// Other is what the agent is working on that it was not assigned, read
	// from its branch or its doing, null when it works on its assignment.
	Other  *string `json:"other"`
	Source Source  `json:"source"`
}

// Context is how full a session's context is.
type Context struct {
	Used        *int   `json:"used"`
	Limit       int    `json:"limit"` // the roster's context
	Compactions *int   `json:"compactions"`
	Source      Source `json:"source"`
}

// Doing is what an agent is doing now: the tool in flight and its target,
// and the one-line summary where one was read.
type Doing struct {
	Tool    string    `json:"tool"`
	Target  string    `json:"target,omitempty"` // a path, the first 120 characters of a command
	Summary *string   `json:"summary"`
	Since   time.Time `json:"since"`
	Source  Source    `json:"source"`
}

// Open are the links that open an agent's session where a person can talk
// to it, null where the launcher or the runtime gave none.
type Open struct {
	RemoteControl *string `json:"remoteControl"` // the Remote Control session's name
	Claude        *string `json:"claude"`        // a link that opens it in the Claude app
	Superset      *string `json:"superset"`      // Superset's workspace id
}

// Outside is a session the formation talked to that skein did not start
// here: another skein project's agent ("acme · hub"), or a session with no
// project.
type Outside struct {
	Label   string `json:"label"`
	Project string `json:"project,omitempty"`
	Agent   string `json:"agent,omitempty"`
	State   string `json:"state"`
	// Description says what the session is: an agent of another skein
	// project, a local session not in a roster.
	Description string  `json:"description"`
	Dir         *string `json:"dir"`
	Session     *string `json:"session"`
}

// Event is one line of the feed: a start, an exit, a failure, a
// compaction, a sideways message, a pause.
type Event struct {
	At     time.Time `json:"at"`
	Agent  string    `json:"agent,omitempty"`
	Kind   string    `json:"kind"`
	What   string    `json:"what"`
	Source Source    `json:"source"`
}

// AgentDetail is /api/v1/p/<project>/agents/<agent>: one agent over a window.
type AgentDetail struct {
	Schema     int          `json:"schema"`
	Project    string       `json:"project"`
	From       time.Time    `json:"from"`
	To         time.Time    `json:"to"`
	Agent      Agent        `json:"agent"`
	Steps      []Step       `json:"steps"` // newest first
	Lifecycle  []Event      `json:"lifecycle"`
	Tokens     Tokens       `json:"tokens"`
	LeftOff    *NowLine     `json:"leftOff"`
	Messages   []Message    `json:"messages"`
	MCP        []MCPServer  `json:"mcp"`
	Background []Background `json:"background"`
	Process    []Process    `json:"process"` // the tree, now
	Unread     []Unread     `json:"unread"`
}

// Step is one tool call.
type Step struct {
	At     time.Time `json:"at"`
	Tool   string    `json:"tool"`
	Target string    `json:"target,omitempty"`
	OK     *bool     `json:"ok"`
	Millis *int64    `json:"millis"`
}

// Tokens is spend over the window and today.
type Tokens struct {
	Window  *TokenCount   `json:"window"`
	Today   *TokenCount   `json:"today"`
	Buckets []TokenBucket `json:"buckets"`
	Source  Source        `json:"source"`
}

// TokenCount is the four counts a turn's usage holds.
type TokenCount struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cacheRead"`
	CacheWrite int64 `json:"cacheWrite"`
}

// TokenBucket is the tokens in one bucket of the window.
type TokenBucket struct {
	Start  time.Time  `json:"start"`
	Tokens TokenCount `json:"tokens"`
}

// NowLine is the agent's last NOW line in its team's run log on main.
type NowLine struct {
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	Source Source    `json:"source"`
}

// Message is one message between two sessions, with where each half was
// read: sent at the sender, received at the reader, or both matched.
type Message struct {
	At   time.Time `json:"at"`
	From string    `json:"from"`
	To   string    `json:"to"`   // an agent, or a team room
	Text *string   `json:"text"` // null at detail = "minimal", redacted otherwise
	// Summary is the message as a list shows it: its first line, or the
	// sender's own summary of it, null where there is none.
	Summary *string `json:"summary"`
	// Provenance is sent, received or both.
	Provenance string `json:"provenance"`
	Delivered  *bool  `json:"delivered"`
	Sideways   bool   `json:"sideways"` // between agents with no reporting line
	Outside    bool   `json:"outside"`  // to or from a session outside the project
	// Inferred is an end that is the project's agent only by the name a
	// session ref carries, "e2e [8f61ba]".
	Inferred bool `json:"inferred,omitempty"`
	Cost     *int `json:"cost"` // tokens the receiver re-read for it
}

// MCPServer is one server's use: per tool, counts, errors, and the last call.
type MCPServer struct {
	Server string    `json:"server"`
	Source string    `json:"source,omitempty"` // plugin, user, project (the hook's mcp_server.source)
	Tools  []MCPTool `json:"tools"`
	Calls  int       `json:"calls"`
	Errors int       `json:"errors"`
	Last   time.Time `json:"last"`
}

// MCPTool is one tool of a server.
type MCPTool struct {
	Tool   string    `json:"tool"`
	Calls  int       `json:"calls"`
	Errors int       `json:"errors"`
	Last   time.Time `json:"last"`
}

// Background is a shell, a monitor, a workflow or a subagent, running or
// done.
type Background struct {
	Kind   string     `json:"kind"` // shell, monitor, workflow, subagent
	What   string     `json:"what"` // the command's first 120 characters, a subagent's type and description
	Status string     `json:"status"`
	Start  time.Time  `json:"start"`
	End    *time.Time `json:"end"`
	Tokens *int64     `json:"tokens"`
	Type   string     `json:"type,omitempty"` // a subagent's type
	Step   string     `json:"step,omitempty"` // a workflow's step, as it says it
}

// Process is one process of an agent's tree: its name, never its
// arguments.
type Process struct {
	PID   int      `json:"pid"`
	Name  string   `json:"name"`
	Kind  string   `json:"kind"`   // runtime, mcp, shell, monitor, other
	Bytes *int64   `json:"bytes"`  // the footprint on macOS, PSS on Linux
	RSS   *int64   `json:"rss"`    // shown, never summed
	CPU   *float64 `json:"cpuPct"` // a percent of one core
	// Children is the processes under it, counted, not listed.
	Children *int `json:"children"`
}

// Usage is resources over a window: the mean, p95 and peak of memory, the
// mean and p95 of CPU, and the samples they rest on.
type Usage struct {
	MemMean *int64   `json:"memMean"`
	MemP95  *int64   `json:"memP95"`
	MemPeak *int64   `json:"memPeak"`
	CPUMean *float64 `json:"cpuMean"`
	CPUP95  *float64 `json:"cpuP95"`
	Samples int      `json:"samples"`
	Thin    bool     `json:"thin"` // under a day of samples
	Source  Source   `json:"source"`
}

// History is /api/v1/p/<project>/history: the project bucketed over a window.
type History struct {
	Schema  int       `json:"schema"`
	Project string    `json:"project"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Bucket  string    `json:"bucket"` // minute, hour, day
	Buckets []Bucket  `json:"buckets"`
	Events  []Event   `json:"events"`
	// Range is as far back as either source reaches.
	Range  Range    `json:"range"`
	Unread []Unread `json:"unread"`
}

// Range is the oldest each source holds.
type Range struct {
	Spool      *time.Time `json:"spool"`
	Transcript *time.Time `json:"transcript"`
}

// Bucket is one bucket of history, and the sources it came from. A bucket
// with none is a gap, never quiet.
type Bucket struct {
	Start    time.Time      `json:"start"`
	Sources  []Source       `json:"sources"`
	States   map[string]int `json:"states"` // agents in each state at the bucket's end
	Messages int            `json:"messages"`
	Turns    int            `json:"turns"`
	Tokens   *TokenCount    `json:"tokens"`
	Usage    *Usage         `json:"usage"`
}

// Relations is /api/v1/p/<project>/relations: one agent's related set over a
// window, for the focus.
type Relations struct {
	Schema   int       `json:"schema"`
	Agent    string    `json:"agent"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Chain    []string  `json:"chain"`    // up to the operator
	Reports  []string  `json:"reports"`  // who reports to it
	Spawned  []string  `json:"spawned"`  // its throwaways and subagents
	Messaged []string  `json:"messaged"` // everyone it sent to or heard from
}

// Capacity is /api/v1/capacity: plan --capacity for a profile. Read-only:
// the numbers are for a person to write into machine.toml.
type Capacity struct {
	Schema  int     `json:"schema"`
	Profile Profile `json:"profile"`
	// Profiles are the names machine.toml declares, so a page can offer
	// each one and never a machine of its own.
	Profiles []ProfileChoice `json:"profiles"`
	Usable   int64           `json:"usableBytes"`
	Roles    []RoleCost      `json:"roles"`
	Binds    string          `json:"binds"` // memory or cpu: which limit binds, unread without a measure
	Cap      *int            `json:"cap"`   // the machine cap that follows, null without a measure for every role
	Fits     []RoleCount     `json:"fits"`  // the most of each role in the roster's ratio
	// Duplicates are the MCP servers running more than once now.
	Duplicates []Duplicate `json:"duplicates"`
	Unread     []Unread    `json:"unread"`
}

// ProfileChoice is one profile a page can offer, and "custom" for a size
// a person types (?profile=custom&ramBytes=).
type ProfileChoice struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	RAM   *int64 `json:"ramBytes"`
}

// Duplicate is an MCP server that runs once per session, with what one
// shared copy would save.
type Duplicate struct {
	Server    string `json:"server"`
	Count     int    `json:"count"`
	Bytes     *int64 `json:"bytes"`
	SaveBytes *int64 `json:"saveBytes"`
}

// Profile is one [profiles.x] of machine.toml, never a hard-coded machine.
type Profile struct {
	Name     string  `json:"name"`
	RAM      int64   `json:"ramBytes"`
	Cores    int     `json:"cores"`
	Reserve  int64   `json:"reserveBytes"`
	Headroom float64 `json:"headroom"`
	Swap     string  `json:"swap"`
}

// RoleCost is a role's measured cost per agent.
type RoleCost struct {
	Role   string `json:"role"`
	Agents int    `json:"agents"`
	Usage  Usage  `json:"usage"`
}

// RoleCount is how many agents of a role fit.
type RoleCount struct {
	Role  string `json:"role"`
	Count int    `json:"count"`
}

// Error is every answer that is not a shape: a project not served, a
// window that does not read, a profile machine.toml does not hold.
type Error struct {
	Schema int    `json:"schema"`
	Error  string `json:"error"`
	// Code says which bound a refused request was past: CodeWindowCap or
	// CodePageLimit (bounds.go). Empty for any other error.
	Code string `json:"code,omitempty"`
}

// Activity is /api/v1/p/<project>/activity: what happened over a window, for
// the views that count rather than show a moment. Every message, for the
// chat, the traffic on the graph and the heatmap, and each agent's tokens
// and MCP calls, for the list's columns. A Snapshot is one moment and an
// AgentDetail one agent, and neither answers "who talked to whom this hour".
type Activity struct {
	Schema   int             `json:"schema"`
	Project  string          `json:"project"`
	From     time.Time       `json:"from"`
	To       time.Time       `json:"to"`
	Messages []Message       `json:"messages"` // oldest first
	Agents   []AgentActivity `json:"agents"`
	Unread   []Unread        `json:"unread"`
}

// AgentActivity is one agent's part of a window.
type AgentActivity struct {
	Agent  string      `json:"agent"`
	Tokens *TokenCount `json:"tokens"` // null when its transcript was not read
	MCP    []MCPServer `json:"mcp"`
}

// Change is one line of /api/v1/events, a server-sent event: something in a
// project changed, so a page reads the shape it shows again. The event
// carries no state of its own, so a missed one costs a refresh and nothing
// else.
type Change struct {
	Schema  int       `json:"schema"`
	Project string    `json:"project"`
	At      time.Time `json:"at"`
	What    string    `json:"what"` // snapshot, agent, history, home
	Agent   string    `json:"agent,omitempty"`
	// Note is what changed, in words, for a page's ticker: a message's
	// first line, an agent starting work. Empty where there is none.
	Note string `json:"note,omitempty"`
}

// Timeline is /api/v1/p/<project>/timeline: each agent over a span, as the
// spool and the transcripts hold it: every change of state, the context at
// each change, and the moments the band marks. A page draws any moment of
// the span from it, as History draws a bucket.
type Timeline struct {
	Schema  int             `json:"schema"`
	Project string          `json:"project"`
	From    time.Time       `json:"from"`
	To      time.Time       `json:"to"`
	Agents  []AgentTimeline `json:"agents"`
	Events  []Event         `json:"events"` // starts, exits, failures, compactions
	Pauses  []Span          `json:"pauses"` // the phase's holds
	Gaps    []Span          `json:"gaps"`   // where neither source holds anything
	Unread  []Unread        `json:"unread"`
}

// AgentTimeline is one agent over the span: the agent as last seen in it,
// its states, and its context.
type AgentTimeline struct {
	Agent   Agent        `json:"agent"`
	States  []Transition `json:"states"`  // oldest first; a null state is not there
	Context []Reading    `json:"context"` // the context in tokens, at each change
}

// Transition is an agent entering a state.
type Transition struct {
	At    time.Time `json:"at"`
	State *string   `json:"state"`
	// Why is what the runtime or skein said of the state: the question it
	// waits on, how far a stand-down is, what holds it. Empty where none.
	Why string `json:"why,omitempty"`
}

// Reading is a value read at a moment.
type Reading struct {
	At    time.Time `json:"at"`
	Value *int64    `json:"value"`
}

// Span is a stretch of time and what it was.
type Span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	What string    `json:"what"`
}

// Samples is /api/v1/p/<project>/samples: every agent's tree sampled at
// points evenly spaced over a window, for the lines and the
// per-role figures over it.
type Samples struct {
	Schema  int            `json:"schema"`
	Project string         `json:"project"`
	Points  []time.Time    `json:"points"`
	Agents  []AgentSamples `json:"agents"`
	Unread  []Unread       `json:"unread"`
}

// AgentSamples is one agent's samples, one per point.
type AgentSamples struct {
	Agent   string   `json:"agent"`
	Samples []Sample `json:"samples"`
}

// Sample is one sample of a tree: null throughout where it was not read.
type Sample struct {
	CPU       *float64  `json:"cpuPct"`
	Bytes     *int64    `json:"bytes"`
	Processes *int      `json:"processes"`
	Tree      []Process `json:"tree"`
}
