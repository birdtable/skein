package runtimetest

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// reads is a fixture whose status reading came from rung.
func reads(rung spec.StatusRung) RungFixture {
	return func() (spec.StatusRung, error) { return rung, nil }
}

// ladderCase is an adapter that declares rung for its status and whose
// fixtures produce the rungs in produced.
func ladderCase(rung spec.StatusRung, produced ...spec.StatusRung) CapsCase {
	d := declared()
	d[spec.CapStatus] = spec.CapEntry{State: spec.CapOn, Reason: "held", Rung: rung}
	c := CapsCase{Runtime: "fake", Declared: d, Fixtures: fixtures()}
	for _, p := range produced {
		c.Ladder = append(c.Ladder, reads(p))
	}
	return c
}

// The suite refuses a status claimed above the highest rung a fixture
// produced: an adapter declaring hooks whose fixture emits only a process
// reading fails, naming both rungs. A claim at or below the highest rung
// produced passes, and so does a status declared off with the rung none.
// An unread status is never a rung: a fixture that fails to read, or that
// reports none, is a fault of its own.
//
// What it costs when this fails: a runtime claims the hooks rung with
// nothing behind it, and a status read from the process table is taken for
// one the runtime gave (R5).
func TestLadderClaim(t *testing.T) {
	t.Parallel()
	off := declared()
	off[spec.CapStatus] = spec.CapEntry{State: spec.CapOff, Reason: "reads no status", Rung: spec.RungNone}
	offCase := CapsCase{Runtime: "fake", Declared: off, Fixtures: fixtures()}
	offCase.Fixtures[spec.CapStatus] = func() error { return errors.New("status: reads no status") }
	unread := ladderCase(spec.RungHooks)
	unread.Ladder = []RungFixture{func() (spec.StatusRung, error) { return "", errors.New("no list") }}
	cases := []struct {
		name string
		c    CapsCase
		want string // "" for a case that keeps its claim
	}{
		{"hooks claimed, process produced", ladderCase(spec.RungHooks, spec.RungProcess), "status claims the hooks rung and the highest its fixtures produced is process"},
		{"hooks claimed, stream produced", ladderCase(spec.RungHooks, spec.RungStream), "highest its fixtures produced is stream"},
		{"stream claimed, process produced", ladderCase(spec.RungStream, spec.RungProcess), "status claims the stream rung"},
		{"hooks claimed, no fixture", ladderCase(spec.RungHooks), "no ladder fixture reads a status"},
		{"hooks claimed, a fixture unread", unread, "could not read a status: no list"},
		{"hooks claimed, a fixture none", ladderCase(spec.RungHooks, spec.RungNone), "no rung a reading comes from"},
		{"hooks claimed, hooks and process produced", ladderCase(spec.RungHooks, spec.RungProcess, spec.RungHooks), ""},
		{"process claimed, hooks produced", ladderCase(spec.RungProcess, spec.RungHooks), ""},
		{"off, none", offCase, ""},
	}
	for _, tc := range cases {
		got := strings.Join(tc.c.Faults(), "\n")
		switch {
		case tc.want == "" && got != "":
			t.Errorf("%s: failed an adapter that keeps its claim: %s", tc.name, got)
		case tc.want != "" && !strings.Contains(got, tc.want):
			t.Errorf("%s: faults %q do not hold %q", tc.name, got, tc.want)
		}
	}
}
