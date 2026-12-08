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
		h    *contract.HookReading
		want contract.Derived
		ok   bool
	}{
		{&contract.HookReading{Kind: contract.HookTurnStart}, contract.Derived{State: contract.Working, Source: contract.SourceHook}, true},
		{&contract.HookReading{Kind: contract.HookAttention, Detail: "permission"}, contract.Derived{State: contract.WaitingOnYou, Note: string(NeedPermission), Source: contract.SourceHook}, true},
		{&contract.HookReading{Kind: contract.HookAttention, Detail: "permission", ToolAfter: true}, contract.Derived{State: contract.Working, Source: contract.SourceHook}, true},
		{&contract.HookReading{Kind: contract.HookTurnEnd}, contract.Derived{State: contract.Idle, Source: contract.SourceHook}, true},
		{&contract.HookReading{Kind: contract.HookSessionStart}, contract.Derived{State: contract.Idle, Source: contract.SourceHook}, true},
		{&contract.HookReading{Kind: contract.HookSessionEnd}, contract.Derived{State: contract.Exited, Source: contract.SourceHook}, true},
		{&contract.HookReading{Kind: contract.HookAttention, Detail: "something new"}, contract.Derived{}, false},
		{&contract.HookReading{Kind: "tool.after"}, contract.Derived{}, false},
		{nil, contract.Derived{}, false},
	}
	for _, c := range cases {
		if got, ok := contract.Past(c.h); got != c.want || ok != c.ok {
			t.Errorf("%+v: %+v %v, want %+v %v", c.h, got, ok, c.want, c.ok)
		}
	}
}
