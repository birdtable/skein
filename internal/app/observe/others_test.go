package observe

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The sessions no agent claims are listed once for status and the view: what
// runs, or may, with its state and folder.
//
// What it costs when this fails: a session whose record could not be read is
// missing from status, so a person reads a folder as free while one may run in
// it, or a dead session is listed as one that runs.
func TestOthers(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rd    spec.SessionRead
		runs  spec.Tri
		state contract.State // "" for one left out
		why   string
	}{
		"idle":           {spec.SessionRead{Record: spec.Session{PID: 7, Name: "side", Cwd: "/box/a", Status: spec.StatusIdle}}, spec.Yes, contract.Idle, ""},
		"working":        {spec.SessionRead{Record: spec.Session{PID: 7, Name: "side", Cwd: "/box/a", Status: spec.StatusBusy}}, spec.Yes, contract.Working, ""},
		"process gone":   {spec.SessionRead{Record: spec.Session{PID: 7, Status: spec.StatusIdle}}, spec.No, "", ""},
		"finished":       {spec.SessionRead{Record: spec.Session{BgState: "done"}}, spec.Unread, "", ""},
		"record unread":  {spec.SessionRead{Path: "/box/7.json", Err: errors.New("cut short")}, spec.Unread, contract.Unknown, "cut short"},
		"process unread": {spec.SessionRead{Record: spec.Session{PID: 7, Cwd: "/box/a", Status: spec.StatusIdle}}, spec.Unread, contract.Unknown, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := Others([]spec.SessionRead{c.rd}, func(spec.SessionRead) spec.Tri { return c.runs })
			if c.state == "" {
				if len(got) != 0 {
					t.Fatalf("listed, and nothing runs: %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("%d listed, want 1: %+v", len(got), got)
			}
			o := got[0]
			if o.State != c.state || !strings.Contains(o.Why, c.why) || o.Runs != c.runs || !errors.Is(o.Err, c.rd.Err) {
				t.Errorf("%+v, want %s, why %q", o, c.state, c.why)
			}
			if o.PID != c.rd.PID() || o.Name != c.rd.Record.Name || o.Cwd != c.rd.Record.Cwd {
				t.Errorf("whose it is: %+v, from %+v", o, c.rd.Record)
			}
		})
	}
}
