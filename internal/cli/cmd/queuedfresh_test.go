package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// skein agent start --fresh that the memory floor queues keeps its
// --fresh: the queue line in the run log says fresh, the plan's queue line
// names it, and when room comes the start that runs it, a later up's, is
// fresh, not a resume. A queue line from before, with no fresh on it, is a
// resume's, as it always was.
//
// What it costs when this fails: a person who asked for a clean session
// gets the old conversation back, its context and its finished ticket with
// it, because the start waited for room.
func TestAQueuedFreshStartStartsFresh(t *testing.T) {
	for _, c := range []struct {
		name  string
		fresh bool // start --fresh, or an old queue line with no field
		want  string
	}{
		{"start --fresh, queued", true, "fresh: asked for with --fresh"},
		{"a queue line from before fresh was recorded", false, "resume: its conversation"},
	} {
		t.Run(c.name, func(t *testing.T) { queuedFresh(t, c.fresh, c.want) })
	}
}

// queuedFresh is the test's run: a start queued under the floor, fresh as
// asked or from an old queue line, then started when room comes, as want.
func queuedFresh(t *testing.T, fresh bool, want string) {
	listing := &noClaudeRunning{}
	t.Cleanup(spec.RegisterProcesses(listing))
	p := downWithAConversation(t)
	memoryShort(t)
	dryRun(t, false)
	if fresh {
		out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", Fresh: true}) })
		if code != ending.Code(ending.Refused) || !strings.Contains(out, "builder is queued 1st: ") || !strings.Contains(out, "; starts fresh: asked for with --fresh") {
			t.Fatalf("start --fresh under the floor: exit %d\n%s", code, out)
		}
	} else {
		_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Queued, Reason: "memory: below the floor"})
	}
	if q, ok := standingLine(t); !ok || q.Fresh != fresh {
		t.Fatalf("the queue line: %+v %v, want fresh %v", q, ok, fresh)
	}
	// a round still under the floor keeps it queued, and fresh
	before := len(p.starts())
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if len(p.starts()) != before || !strings.Contains(out, "queued 1st") || strings.Contains(out, "; starts fresh: asked for with --fresh") != fresh {
		t.Fatalf("up under the floor: exit %d\n%s", code, out)
	}
	if q, ok := standingLine(t); !ok || q.Fresh != fresh {
		t.Fatalf("the queue line after a round: %+v %v, want fresh %v", q, ok, fresh)
	}

	swap(t, &MachineInfo, func(string) machine.Info { a := int64(64 << 30); return machine.Info{Available: &a, Disk: roomyDisk} })
	before = len(p.starts())
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != before+1 {
		t.Fatalf("up with room: exit %d starts %v\n%s", code, p.starts(), out)
	}
	got := lines(t)
	last := got[len(got)-1]
	wantAction := map[bool]string{true: ledger.Started, false: ledger.Resumed}[fresh]
	if !strings.HasPrefix(last, wantAction+" builder: ") || !strings.Contains(last, want) {
		t.Errorf("the start with room: %q, want %s with %q", last, wantAction, want)
	}
	if _, ok := standingLine(t); ok {
		t.Error("the hold stands after the start")
	}
	if listing.asked.Load() == 0 {
		t.Error("the launch check read the machine's command lines, not the test's")
	}
}

// noClaudeRunning is the machine's process table with no claude in its
// command lines. The launch check reads this listing, never the machine's,
// which a loaded machine can hold past its wait, refusing a start the test
// does not mean to refuse.
type noClaudeRunning struct {
	proc.Reader
	asked atomic.Int32
}

// Args is no claude running, counted.
func (n *noClaudeRunning) Args(context.Context, string) ([]spec.ProcArgs, error) {
	n.asked.Add(1)
	return nil, nil
}

// downWithAConversation is acme's builder started once, its transcript
// written, and its pane closed by a stop: down, with a conversation a start
// would resume.
func downWithAConversation(t *testing.T) *project {
	t.Helper()
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("first start: exit %d\n%s", code, out)
	}
	id, err := readLaunched(envDirs(t), "acme", "builder")
	if err != nil || id == "" {
		t.Fatalf("launched %q: %v", id, err)
	}
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	reply := `{"sessionId":"s","type":"assistant","timestamp":"2026-10-21T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1000,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(tx, []byte(reply), 0o600); err != nil {
		t.Fatal(err)
	}
	hs, _ := p.fake.List(context.Background(), "acme")
	for _, h := range hs {
		_ = p.fake.Close(context.Background(), h, time.Second) //nolint:errcheck // the fake
	}
	for _, a := range []string{ledger.Requested, ledger.Closed} {
		_ = ledger.Append(envDirs(t), ledger.Line{At: time.Now(), Project: "acme", Agent: "builder", Action: a, Reason: "test"})
	}
	return p
}

// standingLine is the queue line on acme's builder that stands, and whether
// one does.
func standingLine(t *testing.T) (ledger.Line, bool) {
	t.Helper()
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	return ledger.Holding(ls, "builder")
}

// noRoom reads the ledger and takes no line.
type noRoom struct{ *ledger.Memory }

func (noRoom) Add(context.Context, paths.Dirs, ledger.Line) error {
	return errors.New("no space left on device")
}

// A queued start --fresh whose run log line cannot be
// written says so, since the start that runs it would resume.
//
// What it costs when this fails: a queued start --fresh whose line was not written resumes the old conversation without saying so.
func TestAQueuedFreshStartWhoseLineIsLostSaysSo(t *testing.T) {
	p := downWithAConversation(t)
	memoryShort(t)
	ledger.Use(noRoom{kept})
	t.Cleanup(func() { ledger.Use(kept) })
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", Fresh: true}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "; its --fresh could not be written to the run log (") || !strings.Contains(out, "so the start that runs it resumes: run skein agent start builder --fresh again once it has room") {
		t.Errorf("start --fresh, its line lost: exit %d\n%s", code, out)
	}
}

// A plain start a guard queues, with no --fresh and no --account, logs its
// queued line too, in the reason it printed, as up's round does,
// and its dry run logs nothing (R1).
//
// What it costs when this fails: a person's start is refused and the run
// log has no word of it, so nobody can read back why it waited, or a dry
// run writes the run log.
func TestAPlainQueuedStartLogsItsReason(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams and the machine reader
	p := downWithAConversation(t)
	memoryShort(t)
	dryRun(t, true)
	out, _ := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if q, ok := standingLine(t); ok {
		t.Fatalf("the dry run logged %+v: a dry run writes nothing (R1)\n%s", q, out)
	}
	dryRun(t, false)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "builder is queued 1st: ") {
		t.Fatalf("start under the floor: exit %d\n%s", code, out)
	}
	if q, ok := standingLine(t); !ok || q.Reason == "" || q.Fresh || q.Account != "" || !strings.Contains(out, "builder is queued 1st: "+q.Reason) {
		t.Errorf("the queue line: %+v %v, want one with the reason the start printed and no flags\n%s", q, ok, out)
	}
}
