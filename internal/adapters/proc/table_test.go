package proc

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// go-proc's sample becomes the table: names and parents as read, the CPU
// time used as read, a figure the system would not give is 0 and unread, and
// a process with no start has no CPU percent.
func TestASampleBecomesTheTable(t *testing.T) {
	t.Parallel()
	tb := tableOf(map[int]goproc.Proc{
		4101: {PID: 4101, PPID: 1, Name: "node", Resident: 4096, ResidentRead: true, CPU: time.Second, CPURead: true},
		4188: {PID: 4188, PPID: 4101, Name: "other", Resident: 9, CPU: time.Second},
	}, time.Now())
	if p := tb[4101]; p.Name != "node" || p.PPID != 1 || p.RSS != 4096 || p.Start != "" || p.CPU != 0 {
		t.Errorf("%+v", p)
	}
	if p := tb[4188]; p.RSS != 0 || p.CPU != 0 || p.UsedRead {
		t.Errorf("an unread figure was kept: %+v", p)
	}
	if p := tb[4101]; p.Used != time.Second || !p.UsedRead {
		t.Errorf("the CPU time used was not kept: %+v", p)
	}
}

// A process whose parent's pid names a younger process has no parent: the pid
// was given out again, and the younger one started nothing older than itself.
// One whose parent is older keeps it.
//
// What it costs when this fails: on Windows a tree takes in processes that are
// not its own, and who ends or weighs that tree ends or weighs a stranger's.
func TestAPidGivenOutAgainIsNoParent(t *testing.T) {
	t.Parallel()
	self, parent := os.Getpid(), os.Getppid()
	young, err := goproc.StartOf(self)
	if err != nil {
		t.Fatal(err)
	}
	old, err := goproc.StartOf(parent)
	if err != nil {
		t.Fatal(err)
	}
	if !young.Time().After(old.Time()) {
		t.Fatalf("this process started at %v and its parent at %v, so this proves nothing", young.Time(), old.Time())
	}
	tb := tableOf(map[int]goproc.Proc{
		self:   {PID: self, PPID: parent, Born: young},
		parent: {PID: parent, PPID: self, Born: old}, // as if this process had the pid of its parent's dead parent
	}, time.Now())
	if tb[self].PPID != parent {
		t.Errorf("a parent older than its child was cut off: %+v", tb[self])
	}
	if tb[parent].PPID != 0 {
		t.Errorf("a younger process is read as the parent: %+v", tb[parent])
	}
}

// A tree is its root, then everything below it once, by pid.
func TestATreeIsEverythingBelowItsRoot(t *testing.T) {
	tb := Table{1: {PID: 1}, 10: {PID: 10, PPID: 1}, 12: {PID: 12, PPID: 10}, 11: {PID: 11, PPID: 10}, 20: {PID: 20, PPID: 12}, 30: {PID: 30, PPID: 1}}
	var got []int
	for _, p := range tb.Tree(10) {
		got = append(got, p.PID)
	}
	if !slices.Equal(got, []int{10, 11, 12, 20}) {
		t.Errorf("%v", got)
	}
	if tb.Tree(99) != nil {
		t.Error("a tree under a pid that is not there")
	}
}

// The machine's own table holds this process, under its parent, with a working
// set, its name and the start Start names, which is alive by it and which When
// reads where the system counts no clock ticks; its footprint reads, and a pid
// no process has is ErrGone and has none.
//
// What it costs when this fails: status and the view read no agent's tree, or
// take a live session for a dead one.
func TestThisProcessIsInTheTableWithAFootprint(t *testing.T) {
	tb, err := ReadTable()
	if err != nil {
		t.Fatal(err)
	}
	me, ok := tb[os.Getpid()]
	if !ok || me.PPID != os.Getppid() || me.RSS <= 0 || me.Name == "" || me.Start == "" {
		t.Fatalf("this process in the table: %+v (found %v)", me, ok)
	}
	if got, err := Start(os.Getpid()); err != nil || got != me.Start {
		t.Errorf("Start: %q %v, want %q", got, err, me.Start)
	}
	if Alive(os.Getpid(), me.Start) != spec.Yes {
		t.Error("this process, by its own start, is not alive")
	}
	born, err := goproc.StartOf(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if _, ticks := born.Ticks(); !ticks {
		if at, ok := When(me.Start); !ok || at.After(time.Now()) || at.Before(time.Now().Add(-24*time.Hour)) {
			t.Errorf("its start %q reads as %v (%v)", me.Start, at, ok)
		}
	}
	if _, err := Start(1 << 30); !errors.Is(err, ErrGone) {
		t.Errorf("a pid no process has: %v, want ErrGone", err)
	}
	if b, err := Footprint(os.Getpid()); err != nil || b <= 0 {
		t.Errorf("footprint %d %v", b, err)
	}
	if _, err := Footprint(1 << 30); err == nil {
		t.Error("a pid that is not there had a footprint")
	}
}

func TestWhenReadsLstartAndNotTicks(t *testing.T) {
	got, ok := When("Thu Oct  1 09:05:07 2026")
	if !ok || !got.Equal(time.Date(2026, 10, 1, 9, 5, 7, 0, time.UTC)) {
		t.Errorf("When(lstart) = %v, %v", got, ok)
	}
	if _, ok := When("123456"); ok {
		t.Error("When read clock ticks as a time")
	}
}
