package machine

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestMain keeps the run's environment out of the tests, the child that
// holds a lock among them.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER", "MACHINE_LOCK_HOLD"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// lockers are the two Lockers, held to the same answers.
func lockers() map[string]func() spec.Locker {
	return map[string]func() spec.Locker{
		"files": func() spec.Locker { return Files{} },
		"fake":  func() spec.Locker { return &Fake{} },
	}
}

// within runs f, failing the test when it has not returned in d: a Lock
// that should answer at once and blocks reds here, not at the suite's
// timeout.
func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not answer within %s", what, d)
	}
}

// busy is a lock on a held path, answered at once without wait and once a
// short wait passes, both spec.ErrBusy; let go, the path is taken again.
func busy(t *testing.T, l spec.Locker) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "acme", "watch.lock")
	first, err := l.Lock(path, 0)
	if err != nil {
		t.Fatalf("the first lock: %v", err)
	}
	within(t, 2*time.Second, "a lock on a held path without wait", func() {
		if h, err := l.Lock(path, 0); !errors.Is(err, spec.ErrBusy) || h != nil {
			t.Errorf("held, without wait: %v %v", h, err)
		}
	})
	start := time.Now()
	if _, err := l.Lock(path, 100*time.Millisecond); !errors.Is(err, spec.ErrBusy) || time.Since(start) < 100*time.Millisecond {
		t.Errorf("held, a wait of 100ms: %v after %s", err, time.Since(start))
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	if err := first.Release(); err != nil {
		t.Errorf("a second release: %v", err)
	}
	again, err := l.Lock(path, 0)
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	_ = again.Release()
}

// waits is a lock that waits while the holder lets go: it takes the path
// then, before its wait passes.
func waits(t *testing.T, l spec.Locker) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "slot-0")
	first, err := l.Lock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = first.Release()
	}()
	h, err := l.Lock(path, 5*time.Second)
	if err != nil {
		t.Fatalf("a lock that waits for the release: %v", err)
	}
	_ = h.Release()
}

// The machine's lock is flock(2) on an opened file: a second lock on
// a held path answers busy, without wait at once, and a lock that waits
// takes it when the holder lets go. Its folder is made where it is missing.
//
// What it costs when this fails: two watches run one project, two heavy
// runs share one slot, or a caller that would not wait hangs.
func TestLockIsBusyOnAHeldPathAndTakenOnceLetGo(t *testing.T) {
	busy(t, Files{})
	waits(t, Files{})
}

// A process that holds a lock and dies, by kill -9, lets it go: the
// kernel closes its file, and the next lock takes the path at once.
//
// What it costs when this fails: a crashed watch or job holds its lock all
// night, and every watch or run after it is refused.
func TestLockOfAProcessThatDiesIsLetGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme", "watch.lock")
	c := exec.Command(os.Args[0], "-test.run=^TestHoldingProcess$") //nolint:gosec // this test's own binary
	c.Env = append(testkit.Clean(os.Environ()), "MACHINE_LOCK_HOLD="+path)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Process.Kill(); _ = c.Wait() }()
	sc := bufio.NewScanner(out)
	held := false
	within(t, 30*time.Second, "the child's lock", func() {
		for sc.Scan() {
			if strings.TrimSpace(sc.Text()) == "held" {
				held = true
				return
			}
		}
	})
	if !held {
		t.Fatal("the child never held the lock")
	}
	within(t, 2*time.Second, "a lock on the child's held path", func() {
		if _, err := (Files{}).Lock(path, 0); !errors.Is(err, spec.ErrBusy) {
			t.Errorf("the child's lock: %v", err)
		}
	})
	if err := c.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	h, err := Files{}.Lock(path, 0)
	if err != nil {
		t.Fatalf("after the holder died: %v", err)
	}
	_ = h.Release()
}

// TestHoldingProcess is TestLockOfAProcessThatDiesIsLetGo's child: it holds
// the lock it is named and waits to be killed.
func TestHoldingProcess(t *testing.T) {
	path := os.Getenv("MACHINE_LOCK_HOLD")
	if path == "" {
		t.Skip("the child of TestLockOfAProcessThatDiesIsLetGo")
	}
	if _, err := (Files{}).Lock(path, 0); err != nil {
		t.Fatal(err)
	}
	fmt.Println("held")
	time.Sleep(time.Minute)
}

// The Fake locks in memory with Files' answers, busy, waited for and
// let go, so a test of what takes a lock needs no file; and it says what it
// holds.
func TestFakeLockAnswersAsFilesDo(t *testing.T) {
	for name, l := range lockers() {
		t.Run(name, func(t *testing.T) {
			busy(t, l())
			waits(t, l())
		})
	}
	f := &Fake{}
	h, err := f.Lock("a", 0)
	if err != nil || !f.Held("a") || f.Held("b") {
		t.Fatalf("held: %v %v %v", err, f.Held("a"), f.Held("b"))
	}
	_ = h.Release()
	again, _ := f.Lock("a", 0)
	_ = h.Release() // the first holder's second release frees nothing of the next's
	if !f.Held("a") {
		t.Error("a stale release let the next holder's lock go")
	}
	_ = again.Release()
}
