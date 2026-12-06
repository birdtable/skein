package spec

// A Capability is one thing a runtime can do that skein relies on: the
// sixteen a runtime may declare, and process, whether the process table can
// say the session's process is alive, then output-rewrite, whether it can
// rewrite a tool's output before the model reads it (G-529). A runtime without one has the
// skein feature that needs it switched off, and says so.
type Capability string

// The capabilities, in their fixed order, then process, then output-rewrite.
const (
	CapStatus            Capability = "status"              // a list of sessions skein can read
	CapSessionID         Capability = "session-id"          // takes the session id skein mints at launch
	CapResume            Capability = "resume"              // resumes a session by its id
	CapBrief             Capability = "brief"               // takes the brief at its start
	CapBriefAfterCompact Capability = "brief-after-compact" // takes it again after a compaction
	CapGuardDynamic      Capability = "guard-dynamic"       // a hook that can deny
	CapGuardClosed       Capability = "guard-closed"        // the hook blocks when it fails
	CapAskBlock          Capability = "ask-block"           // a question to a person can be refused
	CapWakeIdle          Capability = "wake-idle"           // a note or a stand-down reaches an idle session
	CapStopBlock         Capability = "stop-block"          // holds a busy session for its stand-down
	CapWaiting           Capability = "waiting"             // says "waiting on you"
	CapMessaging         Capability = "messaging"           // messages between sessions
	CapContextControl    Capability = "context-control"     // compacts at the roster's context
	CapStrictMCP         Capability = "strict-mcp"          // sees only the roster's MCP servers
	CapAccount           Capability = "account"             // usage skein can read before a start
	CapAttach            Capability = "attach"              // a person can attach, or reach it remotely
	CapProcess           Capability = "process"             // its process is in the process table, alive or not
	CapOutputRewrite     Capability = "output-rewrite"      // rewrites a tool's output before the model reads it (G-529)
)

// Capabilities are all of them, in that order.
var Capabilities = []Capability{
	CapStatus, CapSessionID, CapResume, CapBrief, CapBriefAfterCompact, CapGuardDynamic,
	CapGuardClosed, CapAskBlock, CapWakeIdle, CapStopBlock, CapWaiting, CapMessaging,
	CapContextControl, CapStrictMCP, CapAccount, CapAttach, CapProcess, CapOutputRewrite,
}

// A CapabilitySet is what one runtime can do: a capability it lacks is
// absent from it.
type CapabilitySet map[Capability]bool

// Has is whether s holds c.
func (s CapabilitySet) Has(c Capability) bool { return s[c] }
