package statusread

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A seat is busy where any record of it says so, unless that record's process
// ended or the record could not be read.
//
// What it costs when this fails: the plan is not told a seat is at work, and
// may park it to make room.
func TestASeatIsBusyWhereARecordSaysSo(t *testing.T) {
	t.Parallel()
	rec := func(pid int, status string, err error) spec.SessionRead {
		return spec.SessionRead{Record: spec.Session{PID: pid, Status: status}, Err: err}
	}
	r := Reader{Alive: func(pid int, _ string) spec.Tri {
		switch pid {
		case 1:
			return spec.Yes
		case 2:
			return spec.No
		}
		return spec.Unread
	}}
	for name, c := range map[string]struct {
		records []spec.SessionRead
		want    bool
	}{
		"busy":                 {[]spec.SessionRead{rec(1, spec.StatusBusy, nil)}, true},
		"idle":                 {[]spec.SessionRead{rec(1, spec.StatusIdle, nil)}, false},
		"one of two":           {[]spec.SessionRead{rec(1, spec.StatusIdle, nil), rec(1, spec.StatusBusy, nil)}, true},
		"its process unread":   {[]spec.SessionRead{rec(3, spec.StatusBusy, nil)}, true},
		"its process gone":     {[]spec.SessionRead{rec(2, spec.StatusBusy, nil)}, false},
		"an unread record":     {[]spec.SessionRead{rec(1, spec.StatusBusy, errors.New("torn"))}, false},
		"no record of it read": {nil, false},
	} {
		if got := r.saysBusy(c.records); got != c.want {
			t.Errorf("%s: %t, want %t", name, got, c.want)
		}
	}
}

// An agent with a session record is read with when its process began.
//
// What it costs when this fails: a session just resumed or woken is told as
// "hook not firing" before its first hook event.
func TestARecordSaysWhenItsProcessBegan(t *testing.T) {
	t.Parallel()
	began := time.Date(2027, 1, 1, 2, 41, 8, 0, time.UTC)
	in := Input{Members: []Member{{Name: "builder"}}, Ledger: &ledger.Taken{}}
	reads := []spec.SessionRead{{Source: spec.SourceList,
		Record: spec.Session{SessionID: "s-builder", PID: 7, Status: spec.StatusIdle, StartedAt: began.UnixMilli()}}}
	alive := func(int, string) spec.Tri { return spec.Yes }
	in.Gathered = gathered(t, in, reads, nil)
	got := Reader{Dirs: paths.Dirs{State: isolate.TempDir(t)}, Project: "acme", Alive: alive, Holder: alive, Now: time.Now}.Report(t.Context(), in)
	if len(got.Agents) != 1 || !got.Agents[0].Began.Equal(began) {
		t.Errorf("read %+v, want it began at %s", got.Agents, began)
	}
}
