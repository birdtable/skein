package contract

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A turn the account's limit ended reads limited, never idle, and the note
// says until the latest reset of a full window, and unread where the account
// or a full window's reset was not read, or no full window with a reset
// ahead is read: never passed, never idle (R5).
//
// What it costs when this fails: a limited agent reads idle, so every
// weekly limit is a stall notice per agent, and a sweep wakes it to fail
// again.
func TestLimitState(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	hook := func(detail string) *HookReading {
		return &HookReading{Session: "s1", Kind: HookTurnError, Detail: detail, At: now}
	}
	if d, ok := HookSays(hook(TurnLimit), spec.Yes); !ok || d.State != Idle || d.Note != LimitNote {
		t.Errorf("a rate_limit turn: %+v %v, want idle, %q", d, ok, LimitNote)
	}
	if d, _ := HookSays(hook("server_error"), spec.Yes); d.State != Idle || d.Note != "" {
		t.Errorf("another failed turn: %+v, want idle with no note", d)
	}
	if d, _ := HookSays(hook(TurnAccount), spec.Yes); d.State != WaitingOnYou || d.Note != AccountNote {
		t.Errorf("a turn of another account's session: %+v, want waiting on you, %q", d, AccountNote)
	}
	// the runtime's nudge that it sits at its prompt changes nothing of it
	nudge := func(why string) *HookReading {
		return &HookReading{Session: "s1", Kind: HookAttention, Detail: "idle", At: now, Turn: HookTurnError, TurnWhy: why}
	}
	for why, want := range map[string]Derived{TurnAccount: {State: WaitingOnYou, Note: AccountNote}, TurnLimit: {State: Idle, Note: LimitNote}, "server_error": {State: Idle}} {
		want.Source = SourceHook
		if d, ok := HookSays(nudge(why), spec.Yes); !ok || d != want {
			t.Errorf("a nudge after a turn that ended on %s: %+v %v, want %+v", why, d, ok, want)
		}
	}
	pct := func(p float64) *float64 { return &p }
	at := func(d time.Duration) *time.Time { r := now.Add(d); return &r }
	for name, c := range map[string]struct {
		read    bool
		windows []spec.UsageWindow
		want    string
	}{
		"unread":                 {false, nil, LimitNote},
		"the week is full":       {true, []spec.UsageWindow{{Pct: pct(40), Reset: at(time.Hour)}, {Pct: pct(100), Reset: at(2*time.Hour + 40*time.Minute)}}, "limit, until 14:40Z"},
		"both full, the later":   {true, []spec.UsageWindow{{Pct: pct(100), Reset: at(time.Hour)}, {Pct: pct(100), Reset: at(3 * time.Hour)}}, "limit, until 15:00Z"},
		"a full window, unreset": {true, []spec.UsageWindow{{Pct: pct(100), Reset: nil}}, LimitNote},
		"no five-hour window":    {true, []spec.UsageWindow{{Pct: nil, Reset: nil}, {Pct: pct(100), Reset: at(time.Hour)}}, "limit, until 13:00Z"},
		"nothing full: unread":   {true, []spec.UsageWindow{{Pct: pct(3), Reset: at(time.Hour)}}, LimitNote},
		"full, reset behind":     {true, []spec.UsageWindow{{Pct: pct(100), Reset: at(-time.Minute)}}, LimitNote},
	} {
		if got := LimitAs(c.read, c.windows, now); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if until := LimitUntil(c.read, c.windows, now); until.IsZero() != (c.want == LimitNote) {
			t.Errorf("%s: the reset %v, with the note %q", name, until, c.want)
		}
	}
}
