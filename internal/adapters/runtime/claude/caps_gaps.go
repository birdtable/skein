package claude

import "github.com/birdtable/skein/internal/kernel/spec"

// A Gap is something Claude is not known to do whole, with the register row
// that names what is not known: a declared state and its reason, so plan and
// doctor say it as a note and the brief assumes nothing.
type Gap struct {
	// What is the thing, in the words of a note.
	What  string
	State spec.CapState
	// Reason names the gap and its register row.
	Reason string
}

// messagingGap is why messaging is partial: a message sent mid-turn
// arrives, but what the runtime does with it is not documented (G-019).
const messagingGap = "a message between sessions arrives, but whether one sent mid-turn fires UserPromptSubmit, and whether its prompt holds the sender's wrapper, is not documented (G-019)"

// Gaps are what Claude declares partial or off beside its capabilities: the
// mid-turn message, partial and the same entry Declared holds for
// messaging, and a shared MCP server, which no capability names and which
// is off.
func Gaps() []Gap {
	return []Gap{
		{What: "messaging", State: spec.CapPartial, Reason: messagingGap},
		{What: "a shared MCP server", State: spec.CapOff, Reason: "every stdio MCP server runs once per session, so agents with the same server run one copy each; sharing needs the server to speak HTTP and be safe for several sessions (G-032)"},
	}
}

// Notes are Gaps as the lines plan prints for a Claude agent (spec.Noter).
func (*Claude) Notes() []string {
	var out []string
	for _, g := range Gaps() {
		out = append(out, g.What+" is "+string(g.State)+": "+g.Reason)
	}
	return out
}
