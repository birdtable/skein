package guard

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// scopedAccounts is the Accounts port over two accounts, one-a active in
// the home default, which the switcher moves, and one-b it could move to.
type scopedAccounts struct{ mine, other spec.Quota }

func (a scopedAccounts) Reading(string) (spec.Quota, error) { return a.mine, nil }
func (scopedAccounts) Classes() []spec.Class                { return nil }
func (scopedAccounts) Basis(string) (spec.Basis, error)     { return spec.Basis{}, spec.ErrUnread }
func (a scopedAccounts) Movable(string) ([]spec.Quota, bool, error) {
	return []spec.Quota{a.other}, true, nil
}

// weekly is an account at 10% of its five hours and of the week every model
// shares, with its plan-a week at scoped (nil: not read), which resets at
// weekReset.
func weekly(label string, scoped *float64, weekReset time.Time) spec.Quota {
	return spec.Quota{Label: label, ReadAt: read,
		FiveHour: spec.Window{Read: true, Pct: 10, Reset: reset}, SevenDay: spec.Window{Read: true, Pct: 10, Reset: weekReset},
		Scoped: &spec.ScopedWeeks{Windows: []spec.ScopedUse{{Name: "plan-a", Pct: scoped, Reset: &weekReset}}}}
}

// TestScopedWeek is the scoped week's gate: with every account's plan-a week at 97%
// and the week every model shares at 10%, an agent on model-a, which the
// project maps to plan-a, is held until that week resets, and an agent on
// model-b starts. An account whose plan-a week has room takes the start. A
// plan-a week not read, or scoped weeks that could not be read, refuse the
// model-a agent as unread, never as 0, and pass the model-b one; an account
// with no plan-a week holds nothing.
//
// What it costs when this fails: an agent on the scoped model starts on an
// account whose model week is spent and fails at its first turn, or every
// other agent is held for a week it does not spend.
func TestScopedWeek(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := read.Add(5 * time.Minute)
	resets := read.Add(48 * time.Hour)
	at := func(mine, other spec.Quota) *Account {
		return &Account{On: true, Now: func() time.Time { return now }, Accounts: scopedAccounts{mine, other},
			Scoped: map[string]string{"model-a": "plan-a"}}
	}
	start := func(model string) contract.Start {
		return contract.Start{Agent: "builder-2", Model: model, Acct: spec.Account{Home: "default", Label: "one-a", Switched: true}}
	}
	spent := at(weekly("one-a", f64(97), resets), weekly("one-b", f64(97), resets.Add(time.Hour)))
	v := spent.Check(ctx, start("model-a"))
	if !v.Refused || v.Unread || v.Until == nil || !v.Until.Equal(resets) ||
		!strings.Contains(v.Reason, "one-a is at 97% of its plan-a 7-day limit") {
		t.Errorf("model-a, every plan-a week at 97%%, the shared week at 10%%: %+v, want held until %v", v, resets)
	}
	past := start("model-a")
	past.PastLimit = true
	if v := spent.Check(ctx, past); v.Refused || !v.PastLimit || !strings.Contains(v.Reason, "of its plan-a 7-day limit; past it by --past-limit") {
		t.Errorf("model-a, every plan-a week at 97%%, with --past-limit: %+v, want it started past the limit", v)
	}
	if v := spent.Check(ctx, start("model-b")); v.Refused || !strings.Contains(v.Reason, "one-a has room") {
		t.Errorf("model-b beside the same reading: %+v, want it started", v)
	}
	if v := spent.Check(ctx, start("")); v.Refused {
		t.Errorf("an agent on the runtime's own model: %+v, want it started", v)
	}
	roomy := at(weekly("one-a", f64(97), resets), weekly("one-b", f64(20), resets))
	if v := roomy.Check(ctx, start("model-a")); v.Refused || !strings.Contains(v.Reason, "one-b has the most room, at 20%") {
		t.Errorf("model-a with one-b's plan-a week at 20%%: %+v, want it started for the switcher to move", v)
	}
	unread := at(weekly("one-a", nil, resets), weekly("one-b", f64(97), resets))
	if v := unread.Check(ctx, start("model-a")); !v.Refused || !v.Unread || !strings.Contains(v.Reason, "one-a's plan-a week was not read") {
		t.Errorf("model-a, its plan-a week not read: %+v, want unread", v)
	}
	if v := unread.Check(ctx, past); !v.Refused || !v.Unread {
		t.Errorf("model-a, its plan-a week not read, with --past-limit: %+v, want unread: the flag lifts a limit, never a reading", v)
	}
	if v := unread.Check(ctx, start("model-b")); v.Refused {
		t.Errorf("model-b, one-a's plan-a week not read: %+v, want it started", v)
	}
	broken := weekly("one-a", f64(10), resets)
	broken.Scoped = &spec.ScopedWeeks{Why: "the scoped windows are not a list of windows"}
	if v := at(broken, broken).Check(ctx, start("model-a")); !v.Refused || !v.Unread || !strings.Contains(v.Reason, "not a list of windows") {
		t.Errorf("model-a, the scoped weeks unread: %+v, want unread naming why", v)
	}
	if v := at(broken, broken).Check(ctx, start("model-b")); v.Refused {
		t.Errorf("model-b, the scoped weeks unread: %+v, want it started", v)
	}
	none := weekly("one-a", nil, resets)
	none.Scoped = nil
	if v := at(none, none).Check(ctx, start("model-a")); v.Refused {
		t.Errorf("model-a on an account with no plan-a week: %+v, want it started", v)
	}
}
