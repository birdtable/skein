package state

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// The ladder gives the status of the highest rung that spoke, passes over a
// rung it could not read, never takes a running process for an idle one,
// and with no rung speaking gives unknown (R5).
//
// What it costs when this fails: an agent whose hooks went quiet, or whose
// list could not be read, shows idle from the process table alone, and a
// stop or a park takes it for one at its prompt.
func TestLadder(t *testing.T) {
	t.Parallel()
	unread := errors.New("spool locked")
	said := func(s contract.State) contract.Reading { return contract.Reading{Spoke: true, State: s} }
	for name, c := range map[string]struct {
		highest  contract.Rung
		readings map[contract.Rung]contract.Reading
		want     contract.State
		rung     contract.Rung
		spoke    bool
		why      []string // each in Why
	}{
		"no reading is unknown": {contract.RungHooks, nil, contract.Unknown, 0, false, []string{"no rung spoke"}},
		"every rung silent is unknown": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungHooks: {}, contract.RungStream: {}, contract.RungProcess: {}},
			contract.Unknown, 0, false, []string{"no rung spoke"}},
		"the hooks speak over the stream": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungHooks: said(contract.Working), contract.RungStream: said(contract.Idle)},
			contract.Working, contract.RungHooks, true, nil},
		"silent hooks give way to the stream": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungHooks: {}, contract.RungStream: said(contract.WaitingOnYou)},
			contract.WaitingOnYou, contract.RungStream, true, nil},
		"unread hooks give way and are named": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungHooks: {Err: unread}, contract.RungStream: said(contract.Idle)},
			contract.Idle, contract.RungStream, true, []string{"hooks unread: spool locked"}},
		"a gone process speaks when the rungs above are silent": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungProcess: said(contract.Exited)},
			contract.Exited, contract.RungProcess, true, nil},
		"a running process is no idle": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungHooks: {}, contract.RungStream: {}, contract.RungProcess: said(contract.Idle)},
			contract.Unknown, 0, false, []string{"process table unread", "not what it is doing"}},
		"a running process is no working either": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungProcess: said(contract.Working)},
			contract.Unknown, 0, false, []string{"process table unread"}},
		"every rung unread is unknown, each named": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungHooks: {Err: unread}, contract.RungStream: {Err: errors.New("list timed out")}, contract.RungProcess: {Err: errors.New("ps failed")}},
			contract.Unknown, 0, false, []string{"hooks unread: spool locked", "stream unread: list timed out", "process table unread: ps failed"}},
		"an unread rung is no silent one: unread over a spoken lower rung": {contract.RungHooks, map[contract.Rung]contract.Reading{contract.RungStream: {Err: unread}, contract.RungProcess: said(contract.Exited)},
			contract.Exited, contract.RungProcess, true, []string{"stream unread"}},
		"a rung above the runtime's highest is not read": {contract.RungStream, map[contract.Rung]contract.Reading{contract.RungHooks: said(contract.Working), contract.RungStream: said(contract.Idle)},
			contract.Idle, contract.RungStream, true, nil},
		"a runtime with only the process table": {contract.RungProcess, map[contract.Rung]contract.Reading{contract.RungHooks: said(contract.Working), contract.RungStream: said(contract.Working), contract.RungProcess: said(contract.Exited)},
			contract.Exited, contract.RungProcess, true, nil},
	} {
		got := Resolve(c.highest, c.readings)
		if got.State != c.want || got.Spoke != c.spoke || (c.spoke && got.Rung != c.rung) {
			t.Errorf("%s: %+v, want %s from %v (spoke %v)", name, got, c.want, c.rung, c.spoke)
		}
		for _, w := range c.why {
			if !strings.Contains(got.Why, w) {
				t.Errorf("%s: why %q does not say %q", name, got.Why, w)
			}
		}
		if !c.spoke && got.State == contract.Idle {
			t.Errorf("%s: nothing spoke and the state is idle (R5)", name)
		}
	}
	if got := contract.Rungs(); len(got) != 3 || got[0] != contract.RungHooks || got[2] != contract.RungProcess {
		t.Errorf("the ladder is %v, highest first", got)
	}
	for r, w := range map[contract.Rung]string{contract.RungHooks: "hooks", contract.RungStream: "stream", contract.RungProcess: "process table"} {
		if r.String() != w {
			t.Errorf("rung %d is %q, want %q", int(r), r.String(), w)
		}
	}
}
