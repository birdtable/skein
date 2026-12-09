package plan

// Messages across permission-mode classes. With no
// crossSessionInbound set, Claude decides per message from the two
// sessions' classes: one bypasses permission prompts (bypassPermissions),
// the other prompts (default, acceptEdits, auto, dontAsk), and a message
// from one class to the other is held until a person approves it
// (cross-session-messaging, "Control inbound messages"). A child that
// cannot take its parent's messages cannot be tasked, so plan and doctor
// say so before it starts.

import (
	"fmt"
	"slices"
)

// InboundDocs is where Claude says how messages are held and released.
const InboundDocs = "https://code.claude.com/docs/en/cross-session-messaging#control-inbound-messages"

// The two classes, and plan's, which is either.
const (
	ClassBypass    = "bypass"
	ClassPrompting = "prompting"
	// classEither is plan mode, which counts as bypassing in an interactive
	// session with bypass permissions available, and prompting elsewhere.
	classEither = "either"
)

// bypassModes are the modes Claude counts as bypassing permission prompts.
var bypassModes = []string{"bypassPermissions"}

// Class is mode's class. Unset is Claude's default mode, which prompts.
func Class(mode string) string {
	switch {
	case slices.Contains(bypassModes, mode):
		return ClassBypass
	case mode == "plan":
		return classEither
	}
	return ClassPrompting
}

// A LiveMode is the permission mode a running session was last seen in,
// from its transcript, or why it could not be read.
type LiveMode struct {
	Mode   string
	Unread string
}

// Inbound is a warning for each child whose parent's messages Claude will
// hold: the two in different classes, and the child's cross_session_inbound
// unset, so Claude's per-message default decides. A child skein starts
// runs in its configured mode, and bypass is available to it only when that
// mode is bypassPermissions, so its plan mode prompts. A parent that runs outside skein (adopted)
// is the mode live reads off its session, since nothing of skein's set it;
// one skein holds is its configured mode. An explicit hold or refuse is
// the roster's own choice, and is not warned of.
func Inbound(agents []Agent, observed map[string]Observed, live map[string]LiveMode) []string {
	byName := map[string]Agent{}
	for _, a := range agents {
		byName[a.Name] = a
	}
	var out []string
	for _, a := range agents {
		parent, ok := byName[a.Parent]
		if !ok || a.Effective.Inbound != "" {
			continue
		}
		child := Class(a.Effective.Mode)
		if child == classEither {
			child = ClassPrompting
		}
		pmode, pclass := parent.Effective.Mode, Class(parent.Effective.Mode)
		if pclass == classEither {
			pclass = ClassPrompting
		}
		if o := observed[parent.Name]; o.Adopted {
			l, read := live[parent.Name]
			switch {
			case !read || l.Unread != "":
				why := l.Unread
				if !read {
					why = "not read"
				}
				out = append(out, fmt.Sprintf("%s: %s's mode unread (%s): if %s runs in another permission-mode class than %s's %s, messages from %s will be held until a person approves (Claude holds messages across permission-mode classes); cross_session_inbound = \"accept\" on %s takes them, %s",
					a.Name, parent.Name, why, parent.Name, a.Name, modeName(a.Effective.Mode), parent.Name, a.Name, InboundDocs))
				continue
			case Class(l.Mode) == classEither:
				out = append(out, fmt.Sprintf("%s: %s runs in plan mode, which Claude counts as bypassing where bypass is available: messages from %s may be held until a person approves (Claude holds messages across permission-mode classes); cross_session_inbound = \"accept\" on %s takes them, %s",
					a.Name, parent.Name, parent.Name, a.Name, InboundDocs))
				continue
			}
			pmode, pclass = l.Mode, Class(l.Mode)
		}
		if pclass == child {
			continue
		}
		out = append(out, fmt.Sprintf("%s: messages from %s will be held until a person approves (Claude holds messages across permission-mode classes: %s runs in %s, %s in %s); set cross_session_inbound = \"accept\" on %s, or run both in one class, %s",
			a.Name, parent.Name, parent.Name, modeName(pmode), a.Name, modeName(a.Effective.Mode), a.Name, InboundDocs))
	}
	return out
}

// modeName is mode as a warning says it: unset is Claude's default.
func modeName(mode string) string {
	if mode == "" {
		return "default"
	}
	return mode
}

// SkipChecksDocs is where Claude says what bypassPermissions skips and keeps.
const SkipChecksDocs = "https://code.claude.com/docs/en/permission-modes#skip-all-checks-with-bypasspermissions-mode"

// Bypassing is a line for each agent configured to run in
// bypassPermissions: not a refusal, a plain statement of
// what that mode drops and what of skein's still holds in it.
func Bypassing(agents []Agent) []string {
	var out []string
	for _, a := range agents {
		if Class(a.Effective.Mode) != ClassBypass {
			continue
		}
		out = append(out, fmt.Sprintf("%s runs in %s: no permission prompts, and its allow rules have no effect; its deny rules and skein's guards (the phase gate, the ask guard, the heavy-job slot) still hold, %s",
			a.Name, a.Effective.Mode, SkipChecksDocs))
	}
	return out
}

// NoChannel is warning, the operator channel's own words for having none set,
// when the roster has agents: the watch tells the operator what only a
// person can answer, and each notice fails with no channel. Empty warning, no
// channel problem, no line; a project that tells no person ([notify]
// operator = "none") needs none, no line.
func NoChannel(agents []Agent, warning string, none bool) []string {
	if len(agents) == 0 || warning == "" || none {
		return nil
	}
	return []string{warning}
}

// NoRoute is a warning where machine.toml sets an operator channel and the
// roster has agents and no [[notify.route]], not routed: a person is told
// only by a route, so nothing is sent to the channel. With no channel set,
// NoChannel says what there is to say.
func NoRoute(agents []Agent, channel string, routed bool) []string {
	if len(agents) == 0 || channel == "" || routed {
		return nil
	}
	return []string{`machine.toml's [notify] sets the operator's push channel, but skein.toml has no [[notify.route]], so nothing is sent to it: add a route with to = "operator" and channels = ["push"]`}
}
