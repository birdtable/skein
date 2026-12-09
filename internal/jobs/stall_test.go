package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A holder is stalled once its command has used no CPU time for the job's
// stall_after, counted from its last progress and never from when it took
// the slot; a waiter, an unread holder and one no sample has read are not.
//
// What it costs when this fails: a parity run hung at 0% CPU holds the
// machine's heavy slot for two hours and skein job shows a normal holder
// (#396), or a long run that is working reads stalled from its start.
func TestStalledHolder(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	took := now.Add(-2 * time.Hour)
	for _, c := range []struct {
		name    string
		h       Holder
		quiet   time.Duration
		stalled bool
	}{
		{"working for hours", Holder{Slot: 0, Since: took, Progress: now.Add(-5 * time.Minute)}, 5 * time.Minute, false},
		{"quiet past the limit", Holder{Slot: 0, Since: took, Progress: now.Add(-42 * time.Minute)}, 42 * time.Minute, true},
		{"quiet exactly the limit", Holder{Slot: 0, Since: took, Progress: now.Add(-30 * time.Minute)}, 30 * time.Minute, true},
		{"never sampled", Holder{Slot: 0, Since: took}, 0, false},
		{"unread", Holder{Slot: 0, Since: took, Progress: now.Add(-time.Hour), Command: unreadCommand}, 0, false},
		{"a waiter", Holder{Slot: -1, Since: took, Progress: now.Add(-time.Hour)}, 0, false},
	} {
		quiet, stalled := Stalled(c.h, now, 30*time.Minute)
		if quiet != c.quiet || stalled != c.stalled {
			t.Errorf("%s: quiet %s stalled %v, want %s %v", c.name, quiet, stalled, c.quiet, c.stalled)
		}
	}
}

// A tree's sample is the CPU time of what runs below skein job, not of skein
// job itself, whose sampling uses CPU; a process whose CPU time is unread, or
// a root not in the table, makes the sample unread.
func TestATreeSampleLeavesOutItsRoot(t *testing.T) {
	t.Parallel()
	tb := kspec.ProcTable{
		10: {PID: 10, Used: time.Hour, UsedRead: true},
		11: {PID: 11, PPID: 10, Used: 2 * time.Second, UsedRead: true},
		12: {PID: 12, PPID: 11, Used: 3 * time.Second, UsedRead: true},
		20: {PID: 20, PPID: 1, Used: time.Minute, UsedRead: true},
	}
	if s, ok := treeSample(tb, 10); !ok || s != (sample{used: 5 * time.Second, n: 2}) {
		t.Errorf("got %+v %v", s, ok)
	}
	if _, ok := treeSample(tb, 99); ok {
		t.Error("a root not in the table was read")
	}
	tb[12] = kspec.Proc{PID: 12, PPID: 11}
	if _, ok := treeSample(tb, 10); ok {
		t.Error("a process whose CPU time is unread was read as 0")
	}
}

// Progress moves on the first read and whenever the tree's CPU time or its
// processes change, stays while they do not, and is cleared by an unread
// sample until a read starts it again.
func TestProgressMovesOnlyWhenTheTreeUsesCPU(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	var p progress
	var got time.Time
	for i, c := range []struct {
		s    sample
		ok   bool
		want time.Time
	}{
		{sample{0, 0}, true, at(0)},
		{sample{time.Second, 1}, true, at(1)},
		{sample{time.Second, 1}, true, at(1)},
		{sample{time.Second, 1}, true, at(1)},
		{sample{time.Second, 2}, true, at(4)},
		{sample{}, false, time.Time{}},
		{sample{time.Second, 2}, true, at(6)},
	} {
		got = p.next(c.s, c.ok, at(i), got)
		if !got.Equal(c.want) {
			t.Errorf("sample %d: progress %s, want %s", i, got, c.want)
		}
	}
}

// A held run writes its progress into its slot, where every reader of the
// slots sees it, and an unread table clears it there.
//
// What it costs when this fails: the stall is judged in skein job's own
// memory, and status, the stall and wait round and other agents never see it.
func TestAHeldRunRecordsItsProgress(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	h, err := Acquire(context.Background(), spec(dir, 1, "builder", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	t0 := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	table := kspec.ProcTable{10: {PID: 10, UsedRead: true}, 11: {PID: 11, PPID: 10, Used: time.Second, UsedRead: true}}
	// each sample takes its table and its time from steps, on the sampler's
	// own goroutine, so the test shares no variable with it; a nil table, or
	// steps closed, is a table that can't be read
	type step struct {
		table kspec.ProcTable
		at    time.Time
	}
	steps := make(chan step)
	var at time.Time
	read := func() (kspec.ProcTable, error) {
		s, ok := <-steps
		if !ok || s.table == nil {
			return nil, errors.New("the table is not there")
		}
		at = s.at
		return s.table, nil
	}
	tick := make(chan time.Time)
	stop := h.watch(10, read, func() time.Time { return at }, tick)
	progressIs := func(want time.Time) {
		t.Helper()
		st, err := Read(dir, 1)
		if err != nil || len(st.Holders) != 1 {
			t.Fatalf("%+v %v", st, err)
		}
		if got := st.Holders[0].Progress; !got.Equal(want) {
			t.Errorf("the slot says progress %s, want %s", got, want)
		}
	}
	// the tick is taken only once the sample of the step is recorded
	take := func(s step) { steps <- s; tick <- s.at }
	take(step{table, t0})
	progressIs(t0)
	take(step{table, t0.Add(time.Minute)})
	progressIs(t0)
	take(step{nil, t0.Add(2 * time.Minute)})
	close(steps)
	stop()
	progressIs(time.Time{})
}

// A slot held past its job's stall_after with no progress is one of the
// project's stalled runs, with the waiters behind it, and skein job's line
// says how long and since when; another project's holder, and one within
// the limit, are neither.
//
// What it costs when this fails: skein job lists a hung run as a normal
// holder, and the stall and wait round tells no lead.
func TestAStalledSlotIsListedAndFound(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	all := map[string]machine.Job{"heavy-test": {Slots: 2, StallAfter: "30m"}}
	dir, err := Dir(d, "heavy-test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Minute)
	for _, h := range []Holder{
		{Project: "acme", Agent: "builder", PID: os.Getpid(), Command: "npm test", Progress: now.Add(-42 * time.Minute)},
		{Project: "tidy", Agent: "builder", PID: os.Getpid(), Command: "npm test", Progress: now.Add(-42 * time.Minute)},
	} {
		held, err := Acquire(context.Background(), Spec{Dir: dir, Slots: 2, Poll: 2 * time.Millisecond, Holder: h})
		if err != nil {
			t.Fatal(err)
		}
		defer held.Release()
	}
	runs := StalledRuns(d, "acme", all, now)
	if len(runs) != 1 || runs[0].Holder.Agent != "builder" || runs[0].Queue != "heavy-test" || runs[0].Quiet != 42*time.Minute {
		t.Fatalf("stalled runs %+v, want acme/builder's, quiet 42m", runs)
	}
	qs, err := Queues(d, all)
	if err != nil || len(qs) != 1 {
		t.Fatal(qs, err)
	}
	want := "stalled 42m, no CPU time since " + clock.HM(now.Add(-42*time.Minute)) + "; "
	if got := qs[0].StallNote(runs[0].Holder, now); got != want {
		t.Errorf("the line says %q, want %q", got, want)
	}
	if got := qs[0].StallNote(runs[0].Holder, now.Add(-20*time.Minute)); got != "" {
		t.Errorf("a holder within the limit: %q", got)
	}
}

// StalledRead gives the stalled holders of the project's agents, as
// StalledRuns does, and a line for a holder that could not be read, which is
// never said stalled however long ago its last sample was; a holder within
// its limit and another project's are left out.
//
// What it costs when this fails: status says a run whose holder it could
// not read is fine, or calls it stalled.
func TestStalledReadNamesAnUnreadHolder(t *testing.T) { //nolint:paralleltest // serial: it swaps the slots seam
	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	st := Status{Holders: []Holder{
		{Slot: 0, Project: "acme", Agent: "builder-2", Command: "go test ./...", Progress: now.Add(-42 * time.Minute)},
		{Slot: 1, Command: unreadCommand, Progress: now.Add(-3 * time.Hour)},
		{Slot: 2, Project: "acme", Agent: "e2e", Command: "task verify", Progress: now.Add(-time.Minute)},
		{Slot: 3, Project: "tidy", Agent: "builder", Command: "npm test", Progress: now.Add(-time.Hour)},
	}, Waiting: []Holder{{Slot: -1, Project: "acme", Agent: "hub"}}}
	was := slots
	t.Cleanup(func() { slots = was })
	slots = saysStatus{st: st}
	got, unread, why := StalledRead(paths.Dirs{State: isolate.TempDir(t)}, "acme", map[string]machine.Job{"heavy-test": {Slots: 4, StallAfter: "30m"}}, now)
	if len(got) != 1 || got[0].Holder.Agent != "builder-2" || got[0].Quiet != 42*time.Minute || got[0].Waiting != 1 || !slices.Equal(got[0].Waiters, []string{"acme/hub"}) {
		t.Errorf("stalled %+v, want builder-2's alone, quiet 42m, acme/hub waiting", got)
	}
	want := []kspec.UnreadSlot{{Queue: "heavy-test", Slot: 1, Why: "its holder's note could not be read"}}
	if !slices.Equal(unread, want) || why != "" {
		t.Errorf("unread %+v, %q; want %+v", unread, why, want)
	}
}

// saysStatus is a Slots whose Read says st, on every system: stop_test.go's
// fake is unix's alone.
type saysStatus struct {
	kspec.Slots
	st Status
}

func (s saysStatus) Read(string, int) (Status, error) { return s.st, nil }

// With no machine.toml, no slots are declared: the view's reading is none
// and nothing unread, so the page draws no line that lands only with the
// answer. A machine.toml that does not read is why the slots were not.
//
// What it costs when this fails: every machine without machine.toml shows
// its slots as unread, and the home's tiles move when the answer lands.
func TestNoMachineTomlDeclaresNoSlots(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	s, u, why := StalledNow(d)(time.Now())
	if len(s) != 0 || len(u) != 0 || why != "" {
		t.Errorf("no machine.toml read %v, %v, %q; want none and nothing unread", s, u, why)
	}
	if err := os.WriteFile(filepath.Join(d.Config, "machine.toml"), []byte("[jobs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, why := StalledNow(d)(time.Now()); !strings.HasPrefix(why, "machine.toml: ") {
		t.Errorf("a machine.toml that does not parse read why %q; want machine.toml's error", why)
	}
}
