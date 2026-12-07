package guard

import (
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// Words are the words a person reads for code, false when the list has no
// such code.
func Words(code string) (string, bool) {
	c, ok := reasons.Codes()[code]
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
	c, ok := reasons.Codes()[d.ReasonCode]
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
