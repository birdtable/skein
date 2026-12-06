package state

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The table for the list's background states, and waitingFor as the
// note on a waiting session.
func TestTheListsBackgroundStatesMapAsD22Says(t *testing.T) {
	for _, tc := range []struct {
		r     spec.Session
		alive spec.Tri
		clean spec.Tri
		want  contract.State
		note  string
	}{
		{spec.Session{PID: 1, Cwd: "/x", Status: "busy", BgState: BgWorking}, spec.Yes, spec.Unread, contract.Working, ""},
		{spec.Session{PID: 1, Cwd: "/x", BgState: BgWorking}, spec.Yes, spec.Unread, contract.Working, ""},
		{spec.Session{PID: 1, Cwd: "/x", Status: "waiting", WaitingFor: "sandbox request"}, spec.Yes, spec.Unread, contract.WaitingOnYou, "sandbox request"},
		{spec.Session{Cwd: "/x", BgState: BgBlocked, WaitingFor: "worker request"}, spec.Unread, spec.Unread, contract.WaitingOnYou, "worker request"},
		// Blocked on its first prompt is idle, never waiting on you.
		{spec.Session{Cwd: "/x", BgState: BgBlocked, WaitingFor: "idle — send a prompt to start"}, spec.Unread, spec.Unread, contract.Idle, NoPrompt},
		{spec.Session{Cwd: "/x", BgState: BgDone}, spec.Unread, spec.Unread, contract.Idle, Parked},
		{spec.Session{PID: 1, Cwd: "/x", Status: "idle", BgState: BgDone}, spec.Yes, spec.Unread, contract.Idle, ""},
		{spec.Session{Cwd: "/x", BgState: BgFailed}, spec.Unread, spec.Unread, contract.StoppedUnexpectedly, ""},
		{spec.Session{Cwd: "/x", BgState: BgStopped}, spec.Unread, spec.Unread, contract.StoppedUnexpectedly, "stopped outside skein"},
		{spec.Session{Cwd: "/x", BgState: BgStopped}, spec.Unread, spec.Yes, contract.Exited, ""},
		{spec.Session{Cwd: "/x", BgState: "snoozing"}, spec.Unread, spec.Unread, contract.Unknown, ""},
	} {
		rd := spec.SessionRead{Record: tc.r}
		d := Derive(Facts{Record: &rd, Alive: tc.alive, EndedClean: tc.clean})
		if d.State != tc.want || d.Note != tc.note {
			t.Errorf("%+v: %s %q (%s), want %s %q", tc.r, d.State, d.Note, d.Why, tc.want, tc.note)
		}
	}
}
