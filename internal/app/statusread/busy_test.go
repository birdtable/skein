package statusread

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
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
