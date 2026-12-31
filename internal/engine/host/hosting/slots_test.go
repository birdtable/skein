package hosting_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// slotsSaid is rows as a line each: holder, amount, minutes past at of since
// and of read_since, and what is unread.
func slotsSaid(rows []spec.RoomHolding, at time.Time) string {
	minutes := func(t time.Time) string {
		if t.IsZero() {
			return "-"
		}
		return fmt.Sprint(int(t.Sub(at) / time.Minute))
	}
	var out []string
	for _, r := range rows {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s=%d since %s read %s %s", r.Holder, r.Amount, minutes(r.Since), minutes(r.Slot.ReadSince), r.Slot.Unread)))
	}
	return strings.Join(out, "; ")
}

// Read again with nothing moved, the slots' rows say the same, whatever the
// time and a job's progress. A queue that can't be read keeps who held and
// waited and says why, and its own row says since when it is read again.
//
// What it costs when this fails: the database is written each minute with
// nothing new in it, or a queue that can't be read shows every slot free and
// a second heavy job is started beside the first.
func TestASlotsRowChangesOnlyWithWhatItSays(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	after := func(m int) time.Time { return at.Add(time.Duration(m) * time.Minute) }
	check := spec.SlotQueue{Name: "check", Slots: 2, Status: spec.SlotStatus{
		Holders: []spec.SlotHolder{{Slot: 1, Job: "race", Agent: "hub", PID: 41, Command: "go test", Since: after(-3)}, {Slot: 0, Command: spec.SlotUnread}},
		Waiting: []spec.SlotHolder{{Slot: -1, PID: 42, Command: "a", Since: after(-2)}, {Slot: -1, PID: 42, Command: "b", Since: after(-1)}},
	}}
	heavy := spec.SlotQueue{Name: "heavy", Slots: 1}
	both := []spec.SlotQueue{check, heavy}
	var last []spec.RoomHolding
	look := func(what string, minute int, queues []spec.SlotQueue, unread, want string) {
		t.Helper()
		rows := hosting.SlotRows("box", queues, unread, last, after(minute))
		if got := slotsSaid(rows, at); got != want {
			t.Errorf("%s:\n got %s\nwant %s", what, got, want)
		}
		if err := spec.CheckSlots("box", rows); err != nil {
			t.Errorf("%s: the record refuses the rows: %v", what, err)
		}
		last = rows
	}
	const jobs = "check/0=1 since 0 read -; check/1=1 since -3 read -; check/waiting/42=0 since -2 read -; check/waiting/42/2=0 since -1 read -; "
	look("the first look", 0, both, "", "check=2 since 0 read 0; "+jobs+"heavy=1 since 0 read 0")

	before := last
	check.Status.Holders = slices.Clone(check.Status.Holders)
	check.Status.Holders[0].Progress = after(5)
	both[0] = check
	look("nothing moved", 5, both, "", slotsSaid(before, at))
	if !slices.EqualFunc(before, last, spec.RoomHolding.Same) {
		t.Errorf("nothing moved, and the rows went from %+v to %+v", before, last)
	}

	look("one can't be read", 6, []spec.SlotQueue{{Name: "check", Slots: 2, Unread: "denied"}, heavy}, "",
		"check=2 since 6 read - denied; "+jobs+"heavy=1 since 0 read 0")
	look("no queue can be told", 7, nil, "bad file", "check=2 since 7 read - bad file; "+jobs+"heavy=1 since 7 read - bad file")
	look("read again, its jobs over", 8, []spec.SlotQueue{{Name: "check", Slots: 2}, heavy}, "", "check=2 since 8 read 8; heavy=1 since 8 read 8")
	look("a slot more, and heavy gone", 9, []spec.SlotQueue{{Name: "check", Slots: 3}}, "", "check=3 since 9 read 8")
}
