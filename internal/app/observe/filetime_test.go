package observe

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/read"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A record with this process's start as a FILETIME, as Claude writes it on
// Windows, is a live process's and binds to the agent whose binding holds
// skein's start text for that pid.
func TestARecordWithAFiletimeStartBindsToItsAgent(t *testing.T) {
	t.Parallel()
	pid := os.Getpid()
	born, err := goproc.StartOf(pid)
	if err != nil {
		t.Fatal(err)
	}
	// What Claude writes: clock ticks where the system counts a start in
	// them, else, on Windows, a FILETIME, made here from the same time.
	at := born.Time()
	wrote := strconv.FormatInt(116444736000000000+at.Unix()*10_000_000+int64(at.Nanosecond())/100, 10)
	if n, ticks := born.Ticks(); ticks {
		wrote = strconv.FormatUint(n, 10)
	}
	b, err := json.Marshal(map[string]any{"pid": pid, "sessionId": "after-a-clear", "cwd": `C:\acme\elsewhere`,
		"procStart": wrote, "status": "idle"})
	if err != nil {
		t.Fatal(err)
	}
	dir := isolate.TempDir(t)
	if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	reads, err := read.Records(dir)
	if err != nil || len(reads) != 1 {
		t.Fatalf("records %v, %v", reads, err)
	}
	start, err := proc.Start(pid)
	if err != nil {
		t.Fatal(err)
	}
	if got := Alive(reads[0], proc.Alive); got != spec.Yes {
		t.Errorf("alive = %v for procStart %q, this process's start %q", got, reads[0].Record.ProcStart, start)
	}
	p := Match(reads, []contract.Candidate{{Agent: "builder-2", Binding: &spec.Binding{PID: &pid, PIDStart: start}}})
	if len(p.Found) != 1 || len(p.Unmatched) != 0 {
		t.Errorf("found %+v, unmatched %+v", p.Found, p.Unmatched)
	}
}
