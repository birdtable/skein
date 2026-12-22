package proc

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	goproc "github.com/birdtable/go-proc/proc"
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

// The machine's own table holds this process, and its footprint reads.
func TestThisProcessIsInTheTableWithAFootprint(t *testing.T) {
	tb, err := ReadTable()
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := tb[os.Getpid()]; !ok || p.RSS <= 0 || p.Start == "" {
		t.Errorf("%+v %v", p, ok)
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return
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
