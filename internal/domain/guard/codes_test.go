package guard

import (
	"errors"
	"regexp"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// Every guard that exists has reason codes, each code is its guard's and
// says something, and a Decision is kept only with a code on the list, of
// its guard and its outcome (12.2: the reason is a code, never text).
//
// What it costs when this fails: a guard refuses with no code, or with
// one the record cannot count or name, and the decisions table cannot
// group refusals by cause.
func TestReasonCodes(t *testing.T) {
	t.Parallel()
	codes := reasons.Codes()
	t.Run("every guard has a code", func(t *testing.T) {
		t.Parallel()
		has := map[string]bool{}
		for _, c := range codes {
			has[c.Guard] = true
		}
		guards := append([]string{}, Order...)
		for _, tool := range Tools {
			guards = append(guards, tool.Name)
		}
		for _, g := range guards {
			if !has[g] {
				t.Errorf("guard %q has no reason code in codes.go", g)
			}
		}
	})
	t.Run("every code is its guard's and has words", func(t *testing.T) {
		t.Parallel()
		shape := regexp.MustCompile(`^([a-z]+)\.[a-z_]+$`)
		for code, c := range codes {
			m := shape.FindStringSubmatch(code)
			switch {
			case m == nil || m[1] != c.Guard:
				t.Errorf("code %q is not %s.<cause>", code, c.Guard)
			case !builtIn(c.Guard):
				t.Errorf("code %q names no guard that exists: %q", code, c.Guard)
			case c.Words == "":
				t.Errorf("code %q has no words", code)
			}
			d := contract.Decision{Kind: contract.KindGuard, RuleKey: c.Guard, Outcome: c.Outcome, ReasonCode: code}
			if err := Validate(d); err != nil {
				t.Errorf("code %q: its own decision fails: %v", code, err)
			}
		}
		if w, ok := Words("disk.below_floor"); !ok || w != codes["disk.below_floor"].Words {
			t.Errorf("Words(disk.below_floor) = %q, %v", w, ok)
		}
		if _, ok := Words("disk.full of it"); ok {
			t.Error("Words gave words for a code off the list")
		}
	})
	t.Run("a decision off the list fails", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			name string
			d    contract.Decision
			want error
		}{
			{"a code off the list", contract.Decision{Kind: contract.KindGuard, RuleKey: NameDisk, Outcome: contract.Deny, ReasonCode: "disk.full"}, ErrReasonCode},
			{"text for a code", contract.Decision{Kind: contract.KindGuard, RuleKey: NameCap, Outcome: contract.Deny, ReasonCode: "cap 4 reached (4 running)"}, ErrReasonCode},
			{"another guard's code", contract.Decision{Kind: contract.KindGuard, RuleKey: NameCap, Outcome: contract.Deny, ReasonCode: "disk.below_floor"}, ErrReasonCode},
			{"another outcome's code", contract.Decision{Kind: contract.KindGuard, RuleKey: NameDisk, Outcome: contract.Deny, ReasonCode: "disk.unread"}, ErrReasonCode},
			{"a deny with no code", contract.Decision{Kind: contract.KindGuard, RuleKey: "gate", Outcome: contract.Deny}, contract.ErrDecision},
			{"a built-in tool guard under hook_name", contract.Decision{Kind: contract.KindGuard, HookName: "gate", Outcome: contract.Deny, ReasonCode: "gate.phase_holds"}, contract.ErrDecision},
			{"rule and hook both", contract.Decision{Kind: contract.KindGuard, RuleKey: NameCap, HookName: "gate", Outcome: contract.Allow}, contract.ErrDecision},
			{"neither rule nor hook", contract.Decision{Kind: contract.KindGuard, Outcome: contract.Allow}, contract.ErrDecision},
			{"a rule that is no built-in guard", contract.Decision{Kind: contract.KindGuard, RuleKey: "spare", Outcome: contract.Allow}, contract.ErrDecision},
			{"a built-in start check under hook_name", contract.Decision{Kind: contract.KindGuard, HookName: NameCap, Outcome: contract.Allow}, contract.ErrDecision},
			{"another kind", contract.Decision{Kind: "approval", RuleKey: NameCap, Outcome: contract.Allow}, contract.ErrDecision},
			{"another outcome", contract.Decision{Kind: contract.KindGuard, RuleKey: NameCap, Outcome: "approve", ReasonCode: "cap.reached"}, contract.ErrDecision},
		} {
			if err := Validate(c.d); !errors.Is(err, c.want) {
				t.Errorf("%s: Validate(%+v) = %v, want %v", c.name, c.d, err, c.want)
			}
		}
		if err := Validate(contract.Decision{Kind: contract.KindGuard, RuleKey: NameCap, Outcome: contract.Allow}); err != nil {
			t.Errorf("an allow with no code: %v", err)
		}
		if err := Validate(contract.Decision{Kind: contract.KindGuard, RuleKey: "gate", Outcome: contract.Deny, ReasonCode: "gate.phase_holds"}); err != nil {
			t.Errorf("a tool-call guard under rule_key: %v", err)
		}
		if err := Validate(contract.Decision{Kind: contract.KindGuard, HookName: "lint-docs", Outcome: contract.Allow}); err != nil {
			t.Errorf("a team hook under hook_name: %v", err)
		}
	})
}
