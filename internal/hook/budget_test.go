package hook

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// What it costs when this fails: a store that blocks holds a hook until
// Claude kills it, which the session sees as a hook error, or a gate that
// cannot finish lets a push through unrefused.
func TestAnEntryEndsAtItsBudget(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv, and it moves margin
	old := margin
	t.Cleanup(func() { margin = old })

	block := func(x *fixture) {
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		x.d.Load = func(string) (*Project, error) { <-release; return nil, errors.New("released") }
	}
	cases := []struct {
		name, event, guard, payload string
		deny                        bool
	}{
		{"a recording entry", EvSessionStart, "", `{"session_id":"s1","transcript_path":"/h/t.jsonl","cwd":"/w","source":"startup","model":"sonnet"}`, false},
		{"the ask guard", EvPreToolUse, GuardAsk, ask, true},
	}
	for _, c := range cases { //nolint:paralleltest // serial: the parent moves margin
		t.Run(c.name, func(t *testing.T) {
			x := newFixture(t, "builder-2", "building")
			block(x)
			// A margin of the budget less 100 ms leaves the entry 100 ms.
			margin = time.Duration(budgetOf(c.event, c.guard))*time.Second - 100*time.Millisecond
			// The margin is the bound: run came back at its deadline, 100 ms
			// before the budget, because the store never answers.
			code := x.run(c.event, c.guard, c.payload)
			switch {
			case c.deny && (code != 0 || !strings.Contains(x.err.String()+x.out.String(), "could not finish in 40 s")):
				t.Errorf("code %d, err %q, out %q: want the runtime's deny naming the budget", code, x.err.String(), x.out.String())
			case !c.deny && code != 0:
				t.Errorf("code %d, want 0 (R9)", code)
			}
		})
	}
}

// An entry that is not blocked finishes under the margin as it ran before:
// the deadline cuts a stuck store, never a working one.
func TestAnEntryThatIsNotBlockedFinishes(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	if code := x.run(EvSessionStart, "", `{"session_id":"s1","transcript_path":"/h/t.jsonl","cwd":"/w","source":"startup","model":"sonnet"}`); code != 0 {
		t.Fatalf("code %d", code)
	}
	if len(x.bindings) != 1 {
		t.Errorf("%d bindings: the entry was cut before it finished", len(x.bindings))
	}
}

func TestEveryEntryHasOneBudget(t *testing.T) {
	t.Parallel()
	if got := budgetOf(EvPreToolUse, GuardAsk); got != timeoutGuard {
		t.Errorf("guard %d", got)
	}
	if got := budgetOf(EvSessionStart, ""); got != timeoutBrief {
		t.Errorf("brief %d", got)
	}
	if got := budgetOf(EvStop, WaitAtStop); got != timeoutWait {
		t.Errorf("wait %d", got)
	}
}
