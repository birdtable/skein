package machine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func waitFor(dir string, slots int, project, agent string, prio int) spec.SlotSpec {
	return spec.SlotSpec{Dir: dir, Slots: slots, Poll: 2 * time.Millisecond,
		Holder: spec.SlotHolder{Project: project, Agent: agent, Priority: prio, PID: os.Getpid(), Command: "npm test"}}
}

// The slots answer as they did in internal/jobs,
// over the files in a temp folder, the fake gone: no more than
// the slots run at once under contention, and every waiter gets its turn
// (T-84, T-103); a held slot refuses a second holder until it is let go,
// and a job of no slots runs nothing; what a holder records is what a read
// says; a dead waiter holds nothing. The order the slot goes in is
// TestPriorityThenArrival's and TestAWaiterQueuedAheadDuringALockGetsTheSlot's,
// the order a waiter's turn is read by; a dead holder and the cap across
// processes are internal/jobs' TestTheCapHoldsAcrossProcesses.
//
// What it costs when this fails: two test runs share a box built for one,
// each eleven times slower, as a whole night's runs once were.
func TestSlots(t *testing.T) {
	t.Parallel()
	t.Run("contention", func(t *testing.T) {
		t.Parallel()
		slotContention(t, func() spec.Slots { return JobPool{} })
	})
	t.Run("held, released and recorded", func(t *testing.T) {
		t.Parallel()
		slotHeld(t, JobPool{})
	})
	t.Run("dead waiter", func(t *testing.T) {
		t.Parallel()
		slotDead(t)
	})
}

// With the slot held, two builders of another
// project that asked first and an e2e that asked after, the e2e takes the
// slot when it frees, then the builders in the order they asked; each
// waiter is told who holds the slot and who is ahead of it.
//
// What it costs when this fails: the proof of record waits behind every
// builder's run at night, and behind another project's push gate.
func TestPriorityThenArrival(t *testing.T) {
	t.Parallel()
	slotOrder(t, JobPool{})
}

// slotContention: forty waiters on one slot never overlap, on two never
// more than two run, every waiter is done, and the slots are free after.
func slotContention(t *testing.T, mk func() spec.Slots) {
	t.Helper()
	for _, n := range []int{1, 2} {
		s, dir := mk(), t.TempDir()
		var now, most, done atomic.Int32
		var wg sync.WaitGroup
		for i := range 40 {
			wg.Go(func() {
				h, err := s.Acquire(context.Background(), waitFor(dir, n, "acme", "builder", i%2))
				if err != nil {
					t.Error(err)
					return
				}
				c := now.Add(1)
				for m := most.Load(); c > m && !most.CompareAndSwap(m, c); m = most.Load() {
				}
				runtime.Gosched() // a turn for another waiter to overlap, if the cap let it
				now.Add(-1)
				done.Add(1)
				if err := h.Release(); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if most.Load() > int32(n) || done.Load() != 40 {
			t.Errorf("slots %d: at most %d at once, %d done", n, most.Load(), done.Load())
		}
		if st, err := s.Read(dir, n); err != nil || st.Free != n || len(st.Waiting) != 0 || len(st.Holders) != 0 {
			t.Errorf("slots %d after: %v %+v", n, err, st)
		}
	}
}

// slotOrder is TestPriorityThenArrival over one Slots.
func slotOrder(t *testing.T, s spec.Slots) {
	t.Helper()
	dir, ctx := t.TempDir(), context.Background()
	h, err := s.Acquire(ctx, waitFor(dir, 1, "acme", "hub", 0))
	if err != nil {
		t.Fatal(err)
	}
	order := make(chan string, 3)
	var wg sync.WaitGroup
	var mu sync.Mutex
	told := map[string]string{}
	start := func(project, agent string, prio int) {
		ready := make(chan struct{})
		w := waitFor(dir, 1, project, agent, prio)
		w.Waiting = func(held, ahead []spec.SlotHolder) {
			var who []string
			for _, x := range append(held, ahead...) {
				who = append(who, x.Agent)
			}
			mu.Lock()
			told[agent] = strings.Join(who, " ")
			mu.Unlock()
			close(ready)
		}
		wg.Go(func() {
			got, err := s.Acquire(ctx, w)
			if err != nil {
				t.Error(err)
				return
			}
			order <- agent
			_ = got.Release()
		})
		<-ready
	}
	// the slot let go and every waiter done, once, on the passing path and on a red alike: a
	// red leaves no waiter writing in the TempDir as its cleanup removes it
	var once sync.Once
	finish := func() {
		once.Do(func() {
			_ = h.Release()
			wg.Wait()
		})
	}
	t.Cleanup(finish)
	start("zeta", "builder-1", 0)
	start("zeta", "builder-2", 0)
	start("acme", "e2e", 1)
	st, err := s.Read(dir, 1)
	if err != nil || len(st.Holders) != 1 || st.Holders[0].Agent != "hub" || st.Holders[0].Slot != 0 || len(st.Waiting) != 3 ||
		st.Waiting[0].Agent != "e2e" || st.Waiting[1].Agent != "builder-1" || st.Waiting[0].Slot != -1 {
		t.Log(queueDump(dir))
		t.Fatalf("the queue: %v %+v", err, st)
	}
	finish()
	close(order)
	var got []string
	for a := range order {
		got = append(got, a)
	}
	if strings.Join(got, " ") != "e2e builder-1 builder-2" {
		t.Errorf("the order the slot was taken in: %v", got)
	}
	if told["builder-1"] != "hub" || told["builder-2"] != "hub builder-1" || told["e2e"] != "hub" {
		t.Errorf("told %v", told)
	}
}

// queueDump is what a Read of dir's queue reads, raw, for a red queue check: every name in
// waiting/, the dotted ones too, and for each ticket go-files' probe, held and its error, and
// whether its note is there. A waiter is left out of Waiting only where tickets did not list
// it or the probe found it unheld, so this says which.
func queueDump(dir string) string {
	var b strings.Builder
	wd := filepath.Join(dir, waitDir)
	ents, err := os.ReadDir(wd)
	fmt.Fprintf(&b, "%s: %d names, read error %v\n", wd, len(ents), err)
	root, rerr := os.OpenRoot(dir)
	if rerr != nil {
		fmt.Fprintf(&b, "  the root: %v\n", rerr)
	}
	for _, e := range ents {
		name := e.Name()
		if strings.Contains(name, ".") || root == nil {
			fmt.Fprintf(&b, "  %s\n", name)
			continue
		}
		ticket, note := filepath.Join(waitDir, name), filepath.Join(waitDir, name+noteExt)
		_, held, perr := lock.ProbeIn(root, ticket, note)
		_, nerr := root.Lstat(note)
		fmt.Fprintf(&b, "  %s: held %t, probe error %v, note there %t\n", name, held, perr, nerr == nil)
	}
	if root != nil {
		_ = root.Close()
	}
	return b.String()
}

// slotHeld: a held slot refuses a second holder until it is let go; a
// job of no slots runs nothing; what the holder records, a group, is what
// a read says, and a released slot records nothing.
func slotHeld(t *testing.T, s spec.Slots) {
	t.Helper()
	dir, ctx := t.TempDir(), context.Background()
	if _, err := s.Acquire(ctx, spec.SlotSpec{Dir: dir}); err == nil {
		t.Error("a job of no slots gave a slot")
	}
	h, err := s.Acquire(ctx, waitFor(dir, 1, "acme", "builder-2", 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Holder(); h.Number() != 0 || got.Slot != 0 || got.Agent != "builder-2" || got.Since.IsZero() {
		t.Errorf("the holder the slot says: %d %+v", h.Number(), got)
	}
	late, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := s.Acquire(late, waitFor(dir, 1, "acme", "late", 0)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a second holder of a held slot: %v", err)
	}
	rec := h.Holder()
	rec.Group = 4242
	if err := h.Record(rec); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Read(dir, 1); err != nil || len(st.Holders) != 1 || st.Holders[0].Group != 4242 || len(st.Waiting) != 0 {
		t.Errorf("the read after a record: %v %+v", err, st)
	}
	if err := h.Release(); err != nil {
		t.Fatal(err)
	}
	if h.Release() != nil || h.Record(rec) == nil {
		t.Error("a second release failed, or a released slot took a record")
	}
	if st, err := s.Read(dir, 1); err != nil || st.Free != 1 || len(st.Holders) != 0 {
		t.Errorf("the read after a release: %v %+v", err, st)
	}
}

// A waiter reads its turn, then locks a free slot. An e2e that
// queued between the two is ahead of it, and the slot is the e2e's: the
// builder lets it go, and the e2e takes it. Under load, a builder's stale
// turn took the slot from the e2e in about 1 run of 100.
//
// What it costs when this fails: a builder's run goes before the proof of
// record, now and then, and TestPriorityThenArrival fails at random.
func TestAWaiterQueuedAheadDuringALockGetsTheSlot(t *testing.T) { //nolint:paralleltest // serial: it swaps the locking seam
	dir, ctx := t.TempDir(), context.Background()
	root := queueRoot(t, dir)
	builder := waitFor(dir, 1, "acme", "builder-1", 0)
	bt, bname, err := enqueue(ctx, root, builder)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bt.Release() }()
	e2e := waitFor(dir, 1, "acme", "e2e", 1)
	var et *lock.Lock
	var ename string
	was := locking
	t.Cleanup(func() { locking = was })
	locking = func() {
		locking = func() {}
		et, ename, err = enqueue(ctx, root, e2e)
	}
	if h, gerr := grab(root, builder, bname); h != nil || !errors.Is(gerr, errBusy) {
		_ = h.Release()
		t.Fatalf("the builder took the slot from the e2e that queued ahead of it: %v", gerr)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = et.Release() }()
	h, err := grab(root, e2e, ename)
	if err != nil || h == nil {
		t.Fatalf("the e2e did not get the slot the builder let go: %v", err)
	}
	_ = h.Release()
}

// queueRoot is dir, its waiting folder made, held as a root for the test.
func queueRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, waitDir), 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

// deadTicket is a waiter that died while it waited: its ticket and its
// note left, the ticket held by nobody.
func deadTicket(t *testing.T, dir, agent string) string {
	t.Helper()
	root := queueRoot(t, dir)
	name := ticketName(0, 1, 1)
	l, err := lock.TakeIn(root, filepath.Join(waitDir, name), filepath.Join(waitDir, name+noteExt))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Note(spec.SlotHolder{Agent: agent}); err != nil {
		t.Fatal(err)
	}
	// a killed waiter leaves its note: copy it aside over the release, which removes it
	note := filepath.Join(dir, waitDir, name+noteExt)
	b, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, waitDir, name)
}

// slotDead: a waiter that died leaves a ticket nobody holds, which is
// cleared and never waited on.
func slotDead(t *testing.T) {
	t.Helper()
	s, dir, ctx := JobPool{}, t.TempDir(), context.Background()
	stale := deadTicket(t, dir, "ghost")
	soon, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	h, err := s.Acquire(soon, waitFor(dir, 1, "acme", "e2e", 0))
	if err != nil {
		t.Fatalf("a dead waiter was waited on: %v", err)
	}
	defer func() { _ = h.Release() }()
	for _, p := range []string{stale, stale + noteExt} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("the dead waiter's %s is still there: %v", filepath.Base(p), err)
		}
	}
	if st, _ := s.Read(dir, 1); len(st.Holders) != 1 || st.Holders[0].Agent != "e2e" {
		t.Errorf("%+v", st)
	}
}

// A holder's note is beside its lock, whole, and a skein job before
// an older skein job, which wrote its holder into the lock file, still reads as its
// holder for one release; a slot held with neither reads unread, never free.
//
// What it costs when this fails: during the upgrade, skein job lists the
// running jobs as unread and skein job stop refuses every one of them.
func TestAnOlderHoldersFileStillReads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l, err := lock.Take(filepath.Join(dir, "slot-0"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	f, err := os.OpenFile(filepath.Join(dir, "slot-0"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	st, err := JobPool{}.Read(dir, 1)
	if err != nil || len(st.Holders) != 1 || st.Holders[0].Command != spec.SlotUnread || st.Free != 0 {
		t.Errorf("a held slot with no holder written: %v %+v", err, st)
	}
	if _, err := f.WriteString(`{"agent":"builder-2","pid":7,"group":4242,"command":"git push"}` + "\n"); err != nil {
		if !lockShutsOthersOut(t) {
			t.Fatal(err)
		}
		t.Skip("needs a write into a lock file another handle holds, as an older skein job made, and this system refuses it: " + err.Error()) //nolint:forbidigo // tests.admission.5: where a lock shuts the file to every other handle (Windows), no older skein job wrote its holder into one, and the held slot with no holder is measured above
	}
	st, err = JobPool{}.Read(dir, 1)
	if err != nil || len(st.Holders) != 1 || st.Holders[0].Agent != "builder-2" || st.Holders[0].Group != 4242 {
		t.Errorf("an older holder's file: %v %+v", err, st)
	}
}

// A Read holds nothing and writes nothing. With a slot free, a
// waiter holding its ticket and a waiter that died, it says the slot is
// free and the live waiter waits, and every file is as it was: the free
// slot is not made or taken, and the dead waiter's ticket is left for the
// next waiter's turn to clear.
//
// What it costs when this fails: skein job and the view, which only look,
// take a slot or a ticket for an instant and decline a waiter its turn, or
// change the queue they report.
func TestAReadHoldsNothing(t *testing.T) {
	t.Parallel()
	dir, ctx := t.TempDir(), context.Background()
	deadTicket(t, dir, "ghost")
	root := queueRoot(t, dir)
	live, _, err := enqueue(ctx, root, waitFor(dir, 1, "acme", "builder-2", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Release() }()
	before := files(t, dir)
	st, err := JobPool{}.Read(dir, 1)
	if err != nil || st.Free != 1 || len(st.Holders) != 0 || len(st.Waiting) != 1 || st.Waiting[0].Agent != "builder-2" {
		t.Errorf("the read: %v %+v", err, st)
	}
	if after := files(t, dir); after != before {
		t.Errorf("a read changed the files:\n%s\nwas\n%s", after, before)
	}
}

// Two waiters, one that asked first and one that matters more and
// asked after, take a freed slot by priority then arrival, each queued on
// its own go-files ticket, and a third of equal priority goes after the
// first.
//
// What it costs when this fails: the proof of record waits behind a
// builder's run, or a builder that asked first waits behind one that asked
// after.
func TestTwoWaitersGoByPriorityThenArrival(t *testing.T) {
	t.Parallel()
	dir, ctx := t.TempDir(), context.Background()
	h, err := JobPool{}.Acquire(ctx, waitFor(dir, 1, "acme", "hub", 0))
	if err != nil {
		t.Fatal(err)
	}
	order := make(chan string, 3)
	var wg sync.WaitGroup
	wait := func(agent string, prio int) {
		queued := make(chan struct{})
		w := waitFor(dir, 1, "acme", agent, prio)
		w.Waiting = func(_, _ []spec.SlotHolder) { close(queued) }
		wg.Go(func() {
			got, err := JobPool{}.Acquire(ctx, w)
			if err != nil {
				t.Error(err)
				return
			}
			order <- agent
			_ = got.Release()
		})
		<-queued
	}
	wait("builder-1", 0)
	wait("e2e", 1)
	wait("builder-2", 0)
	if st, err := (JobPool{}).Read(dir, 1); err != nil || len(st.Waiting) != 3 ||
		st.Waiting[0].Agent != "e2e" || st.Waiting[1].Agent != "builder-1" || st.Waiting[2].Agent != "builder-2" {
		t.Fatalf("the queue: %v %+v", err, st)
	}
	_ = h.Release()
	wg.Wait()
	close(order)
	var got []string
	for a := range order {
		got = append(got, a)
	}
	if strings.Join(got, " ") != "e2e builder-1 builder-2" {
		t.Errorf("the order the slot was taken in: %v", got)
	}
}

// files is every file below dir with its size and time, one a line.
func files(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fmt.Fprintf(&b, "%s %d %s\n", rel, fi.Size(), fi.ModTime().Format(time.RFC3339Nano))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Two waiters of one process that ask at the same instant, which a Mac's
// clock gives two goroutines, hold two tickets, each sorted in turn.
//
// What it costs when this fails: the two share one ticket, and the one
// that goes first removes it from under the other, whose wait fails.
func TestTwoWaitersAtOneInstantHoldTwoTickets(t *testing.T) {
	t.Parallel()
	a, b := ticketName(0, 1, 7), ticketName(0, 1, 7)
	if a == b || strings.Contains(a, ".") || ticketName(1, 2, 7) > a || ticketName(0, 2, 7) < a {
		t.Errorf("tickets %q and %q", a, b)
	}
}

// A slot an older skein job holds, its command tens of
// thousands of bytes long, reads as its holder.
//
// What it costs when this fails: skein job says "pid 0 ... unread" of a live
// holder, and nobody can tell a stale slot from a held one.
func TestAnOlderHoldersLargeFileReads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l, err := lock.Take(filepath.Join(dir, "slot-0"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	b, err := json.Marshal(spec.SlotHolder{Agent: "builder-2", PID: 90217, Command: strings.Repeat("x", 47_000)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "slot-0"), b, 0o600); err != nil {
		if !lockShutsOthersOut(t) {
			t.Fatal(err)
		}
		t.Skip("needs a write into a lock file another handle holds, as an older skein job made, and this system refuses it: " + err.Error()) //nolint:forbidigo // tests.admission.5: where a lock shuts the file to every other handle (Windows), no older skein job wrote its holder into one
	}
	st, err := JobPool{}.Read(dir, 1)
	if err != nil || len(st.Holders) != 1 || st.Holders[0].Agent != "builder-2" || st.Holders[0].PID != 90217 {
		t.Fatalf("a large older holder: %v, %.200s", err, fmt.Sprint(st.Holders))
	}
}

// A command too long for a slot's note is cut in the note, and the
// job still gets its slot and reads as its holder.
//
// What it costs when this fails: skein job refuses to run a long command.
func TestALongCommandStillTakesASlot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// each < is six bytes as JSON
	long := "bash -c " + strings.Repeat("<é", 40_000)
	h, err := JobPool{}.Acquire(t.Context(), spec.SlotSpec{Dir: dir, Slots: 1, Holder: spec.SlotHolder{Agent: "builder-2", PID: os.Getpid(), Command: long}})
	if err != nil {
		t.Fatalf("%.200s", err)
	}
	defer func() { _ = h.Release() }()
	again := h.Holder()
	again.Tree, again.Command = "t1", long
	if err := h.Record(again); err != nil {
		t.Fatalf("%.200s", err)
	}
	st, err := JobPool{}.Read(dir, 1)
	if err != nil || len(st.Holders) != 1 {
		t.Fatalf("%v, %d holders", err, len(st.Holders))
	}
	got := st.Holders[0]
	if got.Agent != "builder-2" || got.Tree != "t1" || !strings.HasPrefix(got.Command, "bash -c <é") ||
		!strings.HasSuffix(got.Command, " bytes cut]") || !utf8.ValidString(got.Command) || strings.ContainsRune(got.Command, utf8.RuneError) {
		t.Errorf("the holder: %s, %s, command of %d bytes", got.Agent, got.Tree, len(got.Command))
	}
}

// A waiter that is taking its ticket is never swept by a reader looking at
// it: a sweep that probed first and looked for the note after took
// a note written in between for a dead waiter's, and removed a live
// waiter's note and ticket, which the queue then read as held, unread.
//
// What it costs when this fails: a waiter in the queue is read as unread, or
// lost, and the order of the queue's turns with it.
func TestASweepNeverRemovesALiveWaitersNote(t *testing.T) {
	t.Parallel()
	for i := range 150 {
		dir := isolate.TempDir(t)
		if err := os.MkdirAll(filepath.Join(dir, waitDir), 0o700); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		name := ticketName(0, int64(i), os.Getpid())
		stop := make(chan struct{})
		var looks atomic.Int64
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
						waiter(root, name, true)
						looks.Add(1)
					}
				}
			})
		}
		l, err := lock.WaitIn(context.Background(), root, filepath.Join(waitDir, name), filepath.Join(waitDir, name+noteExt))
		if err == nil {
			err = l.Note(noted(spec.SlotHolder{Agent: "e2e", Slot: -1}))
		}
		// every reader looks again, at least, once the note is there
		for seen := looks.Load(); looks.Load() < seen+8; {
			runtime.Gosched()
		}
		close(stop)
		wg.Wait()
		if err != nil {
			t.Fatal(err)
		}
		h, ok := waiter(root, name, false)
		if !ok || h.Agent != "e2e" {
			t.Fatalf("round %d: a live waiter read back as %+v, waiting %v", i, h, ok)
		}
		_ = l.Release()
		_ = root.Close()
	}
}
