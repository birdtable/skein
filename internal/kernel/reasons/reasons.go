// Package reasons is what every face of skein says and none words itself:
// the closed list of reason codes with the words of each, the sentence
// that refuses two skeins of different contracts, and the lines that say
// skein is not up and how a person starts it.
package reasons

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Outcome is what a guard's decision came to, as the decisions table
// records it: the call or start let through, refused, or refused because a
// reading could not be taken.
type Outcome string

// A guard's three outcomes.
const (
	Allow  Outcome = "allow"
	Deny   Outcome = "deny"
	Unread Outcome = "unread"
)

// A Code is one reason code of the closed list: the guard that gives it,
// the outcome it explains and the words a person reads for it. The record
// keeps the code, never the words, and the words are derived here.
type Code struct {
	Guard   string
	Outcome Outcome
	Words   string
}

// Codes is the closed list of reason codes, by code, each a guard's name, a
// dot and the cause. Every guard that exists, each of domain/guard's start checks and
// tool-call guards, has at least one (TestReasonCodes), so a
// guard added without its codes fails the tests, naming it.
func Codes() map[string]Code {
	c := func(guard string, o Outcome, words string) Code {
		return Code{Guard: guard, Outcome: o, Words: words}
	}
	return map[string]Code{
		// The start checks (R4), in decision 51's order.
		"cap.reached": c("cap", Deny, "the fleet's cap is reached"),
		"cap.invalid": c("cap", Unread, "skein.toml's cap is not one of at least 1"),
		"cap.unread":  c("cap", Unread, "what runs could not be counted"),

		"share.full":    c("share", Deny, "the team's share of the cap is taken"),
		"share.no_team": c("share", Unread, "the team is not in skein.toml's [teams]"),
		"share.unread":  c("share", Unread, "what runs could not be counted"),

		"kind.max":    c("kind", Deny, "the kind runs its max"),
		"kind.unread": c("kind", Unread, "what runs could not be counted"),

		"phase.disallows": c("phase", Deny, "the phase allows no agent of this kind"),
		"phase.no_table":  c("phase", Unread, "the phase has no [phases] table in skein.toml"),
		"phase.unread":    c("phase", Unread, "the phase could not be read"),

		"machine.cap_reached": c("machine", Deny, "the machine's cap is reached"),
		"machine.unread":      c("machine", Unread, "the machine's sessions could not be counted"),

		"memory.pressure":    c("memory", Deny, "memory pressure is at machine.toml's limit"),
		"memory.swap":        c("memory", Deny, "swap in use is above machine.toml's swap_used"),
		"memory.below_floor": c("memory", Deny, "the start would leave memory under machine.toml's floor"),
		"memory.unread":      c("memory", Unread, "the machine's memory could not be read"),

		"disk.below_floor":    c("disk", Deny, "free disk is under the floor"),
		"disk.invalid_floor":  c("disk", Unread, "machine.toml's [disk] available is not a size"),
		"disk.unread":         c("disk", Unread, "the free disk could not be read"),
		"account.at_reserve":  c("account", Deny, "every account is at or above the reserve"),
		"account.past_limit":  c("account", Allow, "a full account let through by --past-limit"),
		"account.off":         c("account", Allow, "the account guard is turned off in machine.toml"),
		"account.no_switcher": c("account", Allow, NoSwitcher),
		"account.unread":      c("account", Unread, "the accounts' usage could not be read"),

		"holder.held":   c("holder", Deny, "another live process holds the session"),
		"holder.unread": c("holder", Unread, "who holds the session could not be read"),
		"setup.failed":  c("setup", Deny, "the worktree's last setup run failed"),
		"setup.unread":  c("setup", Unread, "the worktree's setup record could not be read"),

		// The tool-call guards (9.2), as Tools names them.
		"gate.phase_holds":    c("gate", Deny, "the phase holds the push"),
		"gate.powershell":     c("gate", Deny, "a PowerShell line cannot be read"),
		"gate.payload_unread": c("gate", Unread, "the hook's payload could not be read"),
		"gate.roster_unread":  c("gate", Unread, "the roster could not be read"),
		"gate.phase_unread":   c("gate", Unread, "the phase could not be read"),

		"ask.unattended":     c("ask", Deny, "the phase is unattended, so no question is asked"),
		"ask.payload_unread": c("ask", Unread, "the hook's payload could not be read"),
		"ask.roster_unread":  c("ask", Unread, "the roster could not be read"),
		"ask.phase_unread":   c("ask", Unread, "the phase could not be read"),

		"rate.batch_it":     c("rate", Deny, "the receiver has had message_max messages in the window, so batch them"),
		"rate.ceiling":      c("rate", Deny, "the receiver has had message_ceiling messages in the window, so the sender is stopped"),
		"rate.count_unread": c("rate", Unread, "the messages sent could not be counted, so the message passed"),

		"held.receiver_down": c("held", Deny, "the receiver's session does not run, so the message is held for skein to wake it"),
		"held.focused":       c("held", Deny, "the operator is focused on the receiver, so the message waits for the focus to end"),
		"held.past_limit":    c("held", Deny, "the sender is past message_max to the receiver, so the message waits in its inbox with the others"),
		"held.unread":        c("held", Unread, "the receiver's state could not be read, so the message passed"),

		"gui.screen_held":    c("gui", Deny, "the call drives the screen while a person may be using it"),
		"gui.screen_free":    c("gui", Allow, "the screen is free, so the call passed"),
		"gui.measured":       c("gui", Allow, "the screen is held, but the guard only measures"),
		"gui.payload_unread": c("gui", Unread, "the hook's payload could not be read"),
		"gui.rules_unread":   c("gui", Unread, "machine.toml could not be read"),
	}
}

// NoSwitcher is account.no_switcher's words, which a read of the accounts
// says too.
const NoSwitcher = "no account switcher on this machine"

// ContractMismatch refuses a caller of contract theirs where this skein
// speaks contract ours.
func ContractMismatch(theirs, ours string) string {
	return fmt.Sprintf("contract mismatch: the caller speaks contract %s and this skein %s; update the plugin and skein on this host to one release", theirs, ours)
}

// NotKept says that the Engine does not look after project, whose roster is in
// folder: never handed to it, or, with refusal, on its list and not owned,
// for that reason.
func NotKept(project, folder, refusal string) string {
	if refusal != "" {
		return fmt.Sprintf("the Engine can't look after %s, so nothing restarts its agents, and tries again every minute: %s", project, refusal)
	}
	where := "In " + folder
	if folder == "." {
		where = "Here"
	}
	return fmt.Sprintf("the Engine isn't looking after %s, so nothing restarts its agents. %s, run: %s",
		project, where, names.Expand(names.Tool+" {up}"))
}

// RestartEngine is the command a person types to stop the Engine and start
// it again, as the skein installed on this host.
func RestartEngine() string {
	return names.Tool + " " + names.EngineRestart
}

// DoorMismatch refuses a message across the Engine's door where skein-engine
// speaks door engine and the skein beside it door skein: either side says
// it, and the line to type restarts the Engine as the installed release.
func DoorMismatch(engine, skein string) string {
	return fmt.Sprintf("door mismatch: %s speaks door %s and this skein door %s; restart the Engine so both are one release: %s", spec.EngineTitle, engine, skein, RestartEngine())
}

// StartEngine is the command a person types to start a stopped Engine: at a
// terminal it shows what it starts and asks. A command an agent types never
// starts it.
func StartEngine() string {
	return names.Tool + " " + names.EngineStart
}

// NotUp is what a tool call says when skein's Engine is down, which refuses
// it from every hook entry: that a retry won't help, who to tell, and the
// command that starts the Engine.
func NotUp() string {
	return "skein's Engine isn't running, so this tool call is refused and nothing ran. Retrying won't help until it's started: tell your lead. A person starts it with: " + StartEngine()
}

// Rested is NotUp where the Engine's last run stopped by itself, nothing
// having needed it for after: nothing fell, and it is still a person's to
// start.
func Rested(after string) string {
	return "skein's Engine stopped by itself, since nothing had needed it for " + after + ", so this tool call is refused and nothing ran. Retrying won't help until it's started: tell your lead. A person starts it with: " + StartEngine()
}

// StartIt is the line status ends with while the Engine is down.
func StartIt() string {
	return "Start it: " + StartEngine()
}
