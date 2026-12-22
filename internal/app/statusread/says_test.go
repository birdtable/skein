package statusread

import (
	"errors"
	"testing"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What the runtime says of an agent takes nothing from the hook events: its
// list's word while the session lives, and the derived one once it does not.
// It is unknown where the list gave none, where two sessions match, and
// where the turn ended on background tasks, which the runtime lists as busy.
//
// What it costs when this fails: an audit holds the events to themselves
// and finds none missing, or counts one a minute after every turn that left
// a shell running.
func TestTheRuntimesWordHasNoHookEventInIt(t *testing.T) {
	t.Parallel()
	list := func(status string) []spec.SessionRead {
		return []spec.SessionRead{{Record: spec.Session{SessionID: "s1", PID: 7, Status: status}, Source: spec.SourceList}}
	}
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	began := &contract.HookReading{Session: "s1", Kind: contract.HookTurnStart, Turn: contract.HookTurnStart, At: at, TurnAt: at, Asked: at}
	ended := &contract.HookReading{Session: "s1", Kind: contract.HookTurnEnd, Turn: contract.HookTurnEnd, At: at, TurnAt: at, Asked: at}
	shell := *ended
	shell.Background = 1
	unread := list(spec.StatusIdle)
	unread[0].Err = errors.New("cut short")
	for name, c := range map[string]struct {
		a       observed.Agent
		derived contract.State
		want    contract.State
	}{
		"its turn's end never told":   {observed.Agent{Records: list(spec.StatusIdle), Alive: spec.Yes, Hook: began}, contract.Working, contract.Idle},
		"its turn's start never told": {observed.Agent{Records: list(spec.StatusBusy), Alive: spec.Yes, Hook: ended}, contract.Idle, contract.Working},
		"no event read":               {observed.Agent{Records: list(spec.StatusBusy), Alive: spec.Yes}, contract.Working, contract.Working},
		"a shell still runs":          {observed.Agent{Records: list(spec.StatusBusy), Alive: spec.Yes, Hook: &shell}, contract.Working, contract.Unknown},
		"waiting":                     {observed.Agent{Records: list(spec.StatusWaiting), Alive: spec.Yes}, contract.WaitingOnYou, contract.WaitingOnYou},
		"no status":                   {observed.Agent{Records: list(""), Alive: spec.Yes}, contract.Unknown, contract.Unknown},
		"its record unread":           {observed.Agent{Records: unread, Alive: spec.Yes}, contract.Unknown, contract.Unknown},
		"two sessions":                {observed.Agent{Records: append(list(spec.StatusIdle), list(spec.StatusBusy)...)}, contract.Exited, contract.Unknown},
		"its process gone":            {observed.Agent{Records: list(spec.StatusBusy), Alive: spec.No, Hook: began}, contract.StoppedUnexpectedly, contract.StoppedUnexpectedly},
		"never started":               {observed.Agent{}, contract.NotStarted, contract.NotStarted},
		"starting":                    {observed.Agent{}, contract.Starting, contract.Unknown},
	} {
		if got := runtimeSays(c.a, c.derived); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
