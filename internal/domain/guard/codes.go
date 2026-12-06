package guard

import (
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/domain/guard/contract"
)

// A Code is one reason code of the closed list: the guard that gives it,
// the outcome it explains and the words a person reads for it. The record
// keeps the code, never the words (12.2), and the words are derived here.
type Code struct {
	Guard   string
	Outcome contract.Outcome
	Words   string
}

// Codes is the closed list of reason codes, by code, each a guard's name, a
// dot and the cause. Every guard that exists, each start check in Order and
// each tool-call guard in Tools, has at least one (TestReasonCodes), so a
// guard added without its codes fails the tests, naming it.
func Codes() map[string]Code {
	c := func(guard string, o contract.Outcome, words string) Code {
		return Code{Guard: guard, Outcome: o, Words: words}
	}
	return map[string]Code{
		// The start checks (R4), in decision 51's order.
		"cap.reached": c(NameCap, contract.Deny, "the project's cap is reached"),
		"cap.invalid": c(NameCap, contract.Unread, "skein.toml's cap is not one of at least 1"),
		"cap.unread":  c(NameCap, contract.Unread, "what runs could not be counted"),

		"share.full":    c(NameShare, contract.Deny, "the team's share of the cap is taken"),
		"share.no_team": c(NameShare, contract.Unread, "the team is not in skein.toml's [teams]"),
		"share.unread":  c(NameShare, contract.Unread, "what runs could not be counted"),

		"kind.max":    c(NameKind, contract.Deny, "the kind runs its max"),
		"kind.unread": c(NameKind, contract.Unread, "what runs could not be counted"),

		"phase.disallows": c(NamePhase, contract.Deny, "the phase allows no agent of this kind"),
		"phase.no_table":  c(NamePhase, contract.Unread, "the phase has no [phases] table in skein.toml"),
		"phase.unread":    c(NamePhase, contract.Unread, "the phase could not be read"),

		"machine.cap_reached": c(NameMachine, contract.Deny, "the machine's cap is reached"),
		"machine.unread":      c(NameMachine, contract.Unread, "the machine's sessions could not be counted"),

		"memory.pressure":    c(NameMemory, contract.Deny, "memory pressure is at machine.toml's limit"),
		"memory.swap":        c(NameMemory, contract.Deny, "swap in use is above machine.toml's swap_used"),
		"memory.below_floor": c(NameMemory, contract.Deny, "the start would leave memory under machine.toml's floor"),
		"memory.unread":      c(NameMemory, contract.Unread, "the machine's memory could not be read"),

		"disk.below_floor":    c(NameDisk, contract.Deny, "free disk is under the floor"),
		"disk.invalid_floor":  c(NameDisk, contract.Unread, "machine.toml's [disk] available is not a size"),
		"disk.unread":         c(NameDisk, contract.Unread, "the free disk could not be read"),
		"account.at_reserve":  c(NameAccount, contract.Deny, "every account is at or above the reserve"),
		"account.past_limit":  c(NameAccount, contract.Allow, "a full account let through by --past-limit"),
		"account.off":         c(NameAccount, contract.Allow, "the account guard is turned off in machine.toml"),
		"account.no_switcher": c(NameAccount, contract.Allow, "no account switcher on this machine"),
		"account.unread":      c(NameAccount, contract.Unread, "the accounts' usage could not be read"),

		"holder.held":   c(NameHolder, contract.Deny, "another live process holds the session"),
		"holder.unread": c(NameHolder, contract.Unread, "who holds the session could not be read"),

		// The tool-call guards (9.2), as Tools names them.
		"gate.phase_holds":    c("gate", contract.Deny, "the phase holds the push"),
		"gate.powershell":     c("gate", contract.Deny, "a PowerShell line cannot be read"),
		"gate.payload_unread": c("gate", contract.Unread, "the hook's payload could not be read"),
		"gate.roster_unread":  c("gate", contract.Unread, "the roster could not be read"),
		"gate.phase_unread":   c("gate", contract.Unread, "the phase could not be read"),

		"ask.unattended":     c("ask", contract.Deny, "the phase is unattended, so no question is asked"),
		"ask.payload_unread": c("ask", contract.Unread, "the hook's payload could not be read"),
		"ask.roster_unread":  c("ask", contract.Unread, "the roster could not be read"),
		"ask.phase_unread":   c("ask", contract.Unread, "the phase could not be read"),

		"rate.batch_it":     c("rate", contract.Deny, "the receiver has had message_max messages in the window, so batch them"),
		"rate.count_unread": c("rate", contract.Unread, "the messages sent could not be counted, so the message passed"),

		"held.receiver_down": c("held", contract.Deny, "the receiver's session does not run, so the message is held for skein to wake it"),
		"held.focused":       c("held", contract.Deny, "the operator is focused on the receiver, so the message waits for the focus to end"),
		"held.unread":        c("held", contract.Unread, "the receiver's state could not be read, so the message passed"),

		"gui.screen_held":    c("gui", contract.Deny, "the call drives the screen while a person may be using it"),
		"gui.screen_free":    c("gui", contract.Allow, "the screen is free, so the call passed"),
		"gui.measured":       c("gui", contract.Allow, "the screen is held, but the guard only measures"),
		"gui.payload_unread": c("gui", contract.Unread, "the hook's payload could not be read"),
		"gui.rules_unread":   c("gui", contract.Unread, "machine.toml could not be read"),
	}
}

// Words are the words a person reads for code, false when the list has no
// such code.
func Words(code string) (string, bool) {
	c, ok := Codes()[code]
	return c.Words, ok
}

// ErrReasonCode is what a Decision whose code is off the list fails with.
var ErrReasonCode = errors.New("reason code")

// Validate is whether d is a guard's decision the record may keep: well
// formed (contract.Decision.Check), its rule a built-in guard (a start check
// in Order or a tool-call guard in Tools) and its hook never one, since
// hook_name is a team [[hook]]'s alone, and its code on the closed list, of
// that guard and that outcome. A code outside the list fails.
func Validate(d contract.Decision) error {
	if err := d.Check(); err != nil {
		return err
	}
	if d.RuleKey != "" && !builtIn(d.RuleKey) {
		return fmt.Errorf("%w: rule %q is no built-in guard", contract.ErrDecision, d.RuleKey)
	}
	if d.HookName != "" && builtIn(d.HookName) {
		return fmt.Errorf("%w: %q is a built-in guard, so it decides under rule_key, not hook_name", contract.ErrDecision, d.HookName)
	}
	if d.ReasonCode == "" {
		return nil // an allow with nothing to say
	}
	c, ok := Codes()[d.ReasonCode]
	switch {
	case !ok:
		return fmt.Errorf("%w %q is not on the list", ErrReasonCode, d.ReasonCode)
	case c.Guard != d.Guard():
		return fmt.Errorf("%w %q is %s's, not %s's", ErrReasonCode, d.ReasonCode, c.Guard, d.Guard())
	case c.Outcome != d.Outcome:
		return fmt.Errorf("%w %q explains %s, not %s", ErrReasonCode, d.ReasonCode, c.Outcome, d.Outcome)
	}
	return nil
}

// builtIn is whether name is one of skein's own guards: a start check or a
// tool-call guard.
func builtIn(name string) bool { return startCheck(name) || toolGuard(name) }

func startCheck(name string) bool { return slices.Contains(Order, name) }

func toolGuard(name string) bool {
	for _, t := range Tools {
		if t.Name == name {
			return true
		}
	}
	return false
}
