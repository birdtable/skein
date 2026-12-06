package state

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// A past moment's state is what the agent's last hook event by then
// says, by the live rule: a turn begun is working, a wait asked and not
// yet answered is waiting on you, answered is working, a turn ended is
// idle, and a session ended is exited. A kind or why it does not know
// says nothing, and no event says nothing.
//
// What it costs when this fails: the view's past snapshot names a state
// the live rule would not have, so the two disagree about one moment.
func TestAPastMomentsStateIsItsLastHookEventsWord(t *testing.T) {
	cases := []struct {
		h    *HookReading
		want Derived
		ok   bool
	}{
		{&HookReading{Kind: HookTurnStart}, Derived{State: contract.Working, Source: SourceHook}, true},
		{&HookReading{Kind: HookAttention, Detail: "permission"}, Derived{State: contract.WaitingOnYou, Note: string(NeedPermission), Source: SourceHook}, true},
		{&HookReading{Kind: HookAttention, Detail: "permission", ToolAfter: true}, Derived{State: contract.Working, Source: SourceHook}, true},
		{&HookReading{Kind: HookTurnEnd}, Derived{State: contract.Idle, Source: SourceHook}, true},
		{&HookReading{Kind: HookSessionStart}, Derived{State: contract.Idle, Source: SourceHook}, true},
		{&HookReading{Kind: HookSessionEnd}, Derived{State: contract.Exited, Source: SourceHook}, true},
		{&HookReading{Kind: HookAttention, Detail: "something new"}, Derived{}, false},
		{&HookReading{Kind: "tool.after"}, Derived{}, false},
		{nil, Derived{}, false},
	}
	for _, c := range cases {
		if got, ok := Past(c.h); got != c.want || ok != c.ok {
			t.Errorf("%+v: %+v %v, want %+v %v", c.h, got, ok, c.want, c.ok)
		}
	}
}
