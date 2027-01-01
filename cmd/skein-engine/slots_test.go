package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The machine file's queues are read with who holds and waits in each, a
// secret in a command masked. A slot taken in a queue whose folder was not
// there, each that waits for one and one let go are noticed at once, and neither
// a look nor a waiter's own polling is a notice.
//
// What it costs when this fails: a slot's row is a minute behind its job, a
// secret on a command line is kept in the database, or the Engine reads the
// slots' files without a pause for as long as it runs.
func TestAJobSlotIsReadAsItMoves(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, Config: filepath.Join(root, "config"), State: filepath.Join(root, "state")}
	js := jobSlots(d, watching(t.Context(), t.Logf, "a slot is read"))
	if qs, err := js.Read(); err != nil || qs != nil {
		t.Fatalf("with no machine file: %+v, %v", qs, err)
	}
	path, err := d.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Dir(path), filepath.Join(d.State, "jobs")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte("[jobs.check]\nslots = 1\nmatch = [\"task check\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, err := jobs.Dir(d, "check")
	if err != nil {
		t.Fatal(err)
	}
	// until looks as the engine does, a watch and then a look at each notice,
	// until one finds want.
	until := func(what string, want func(spec.SlotStatus) bool) spec.SlotStatus {
		t.Helper()
		end := time.After(noticed)
		for {
			moved := js.Moved()
			qs, err := js.Read()
			if err != nil || len(qs) != 1 || qs[0].Name != "check" || qs[0].Slots != 1 || qs[0].Unread != "" {
				t.Fatalf("%s: read %+v, %v", what, qs, err)
			}
			if want(qs[0].Status) {
				return qs[0].Status
			}
			select {
			case <-moved:
			case <-end:
				t.Fatalf("%s: not noticed within %s: %+v", what, noticed, qs[0].Status)
			}
		}
	}
	free := func(s spec.SlotStatus) bool { return len(s.Holders)+len(s.Waiting) == 0 }
	until("no job", free)
	held, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: 1, Holder: jobs.Holder{PID: os.Getpid(), Command: "deploy --token=hunter2hunter2"}})
	if err != nil {
		t.Fatal(err)
	}
	s := until("taken", func(s spec.SlotStatus) bool { return len(s.Holders) == 1 && s.Holders[0].Command != spec.SlotUnread })
	if got := s.Holders[0]; got.PID != os.Getpid() || !strings.HasPrefix(got.Command, "deploy --token=") || strings.Contains(got.Command, "hunter2") {
		t.Errorf("the slot is held by %+v, want this process with its token masked", got)
	}
	waited := make(chan error, 2)
	for n := 1; n <= 2; n++ { // the second's ticket moves the waiters' folder alone
		go func() {
			next, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: 1, Holder: jobs.Holder{PID: os.Getpid(), Command: "next"}, Poll: 20 * time.Millisecond})
			if err == nil {
				err = next.Release()
			}
			waited <- err
		}()
		until(fmt.Sprintf("%d waiting", n), func(s spec.SlotStatus) bool { return len(s.Waiting) == n && s.Waiting[n-1].Command == "next" })
	}
	if n := noticesOver(t, js, time.Second); n > 5 {
		t.Errorf("a queue two wait in was noticed %d times in a second with nothing moved", n)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-waited; err != nil {
			t.Fatal(err)
		}
	}
	until("let go", free)
}

// A slot file an older program wrote holds its command raw: no look shows it,
// the first or one after it.
//
// What it costs when this fails: a secret on a command line is kept in the
// database.
func TestARawCommandInASlotIsNeverShown(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, Config: filepath.Join(root, "config"), State: filepath.Join(root, "state")}
	path, err := d.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[jobs.check]\nslots = 1\nmatch = [\"task check\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, err := jobs.Dir(d, "check")
	if err != nil {
		t.Fatal(err)
	}
	held, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: 1, Holder: jobs.Holder{PID: os.Getpid(), Command: "deploy --token=" + "hunter2hunter2"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	js := jobSlots(d, watching(t.Context(), t.Logf, "a slot is read"))
	for look := 1; look <= 2; look++ {
		qs, err := js.Read()
		if err != nil || len(qs) != 1 || len(qs[0].Status.Holders) != 1 {
			t.Fatalf("look %d: read %+v, %v", look, qs, err)
		}
		if got := qs[0].Status.Holders[0].Command; strings.Contains(got, "hunter2") || !strings.HasPrefix(got, "deploy --token=") {
			t.Errorf("look %d shows %q, want its token masked", look, got)
		}
	}
}

// noticesOver is how many notices js gives over d as the engine looks at
// each: a watch, then a look.
func noticesOver(t *testing.T, js process.JobSlots, d time.Duration) int {
	t.Helper()
	n := 0
	for end := time.After(d); ; n++ {
		moved := js.Moved()
		if _, err := js.Read(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-moved:
		case <-end:
			return n
		}
	}
}
