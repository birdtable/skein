package perf

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

// heapRead is a ReadPid whose memory is this test's own live heap, so a
// planted copy is real memory held and the read is the same on every
// system.
func heapRead(int) (PidRead, error) {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return PidRead{Memory: int64(m.HeapAlloc), MemoryKind: "heap", MemoryRead: true}, nil
}

// The memory figures' control: the same sampler and judge are red on a
// process that holds a copy of the fleet's rows and green on the quiet
// one, an unread figure with a limit is red, and one with none is printed
// unread.
//
// What it costs when this fails: a copy of the fleet's rows held in memory
// grows the Engine and every worker with the fleet's history, and the
// silent budget would call it quiet.
func TestTheMemoryFiguresRedOnAHeldCopyOfTheRowsAndPassQuiet(t *testing.T) {
	t.Parallel()
	watched := []Watched{{Of: "engine", PID: 1}, {Of: "worker", PID: 2}}
	quiet, err := SampleMemory(SilentMemory, watched, heapRead)
	if err != nil {
		t.Fatal(err)
	}
	most := quiet[0].Value + 32
	limits := SilentLimits{SilentMemory: {"engine": {Limit: &most}, "worker": {Limit: &most}}}
	if got := CheckSilent(quiet, limits); len(got) != 0 {
		t.Fatalf("the quiet process is red: %q", got)
	}

	held := make([][]byte, 0, 8) // the plant: the rows copied and kept
	for range 8 {
		b := make([]byte, 8<<20)
		for i := range b {
			b[i] = byte(i) // touched, so it is held
		}
		held = append(held, b)
	}
	planted, err := SampleMemory(SilentMemory, watched, heapRead)
	runtime.KeepAlive(held)
	if err != nil {
		t.Fatal(err)
	}
	got := CheckSilent(planted, limits)
	if len(got) != 2 || !strings.HasPrefix(got[0], "engine memory_mb: ") || !strings.Contains(got[0], "MB, over its limit of") {
		t.Fatalf("the held copy is not red for both processes: %q", got)
	}

	unread := func(int) (PidRead, error) { return PidRead{MemoryUnread: "the system gave no footprint"}, nil }
	figs, err := SampleMemory(SilentMemoryIdle, watched, unread)
	if err != nil {
		t.Fatal(err)
	}
	if got := CheckSilent(figs, SilentLimits{SilentMemoryIdle: {"engine": {Limit: &most}}}); len(got) != 1 || !strings.Contains(got[0], unreadCell) {
		t.Errorf("an unread figure with a limit: %q", got)
	}
	if got := CheckSilent(figs, nil); len(got) != 0 {
		t.Errorf("an unread figure with no limit is red: %q", got)
	}
	if tab := SilentTable("quiet", figs, nil); !strings.Contains(tab, unreadCell) || !strings.Contains(tab, "the system gave no footprint") {
		t.Errorf("the table does not say unread:\n%s", tab)
	}
}

// A process the read cannot find is an error, not a figure of 0.
func TestSampleMemoryRefusesAProcessItCannotFind(t *testing.T) {
	t.Parallel()
	gone := func(int) (PidRead, error) { return PidRead{}, errors.New("no such process") }
	if _, err := SampleMemory(SilentMemory, []Watched{{Of: "engine", PID: 9}}, gone); err == nil {
		t.Fatal("a lost process gave a figure")
	}
}
