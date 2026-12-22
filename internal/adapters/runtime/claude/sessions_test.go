package claude

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// home is a config home for the fake: what its list prints, its record
// files, and its mode.
func home(t *testing.T, list string, records map[string]string, mode string) string {
	t.Helper()
	d := t.TempDir()
	write := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if list != "" {
		write(filepath.Join(d, "fake-agents.json"), list)
	}
	for name, body := range records {
		write(filepath.Join(d, "sessions", name), body)
	}
	if mode != "" {
		write(filepath.Join(d, "fake-mode"), mode)
	}
	return d
}

const (
	sidHub = "11111111-1111-4111-8111-111111111111"
	sidB2  = "33333333-3333-4333-8333-333333333333"
)

// Three accounts' homes and a broken one: the list is read in each with its
// own CLAUDE_CONFIG_DIR; each entry takes procStart and statusUpdatedAt
// from its record and nothing else; a session seen in two homes is one,
// the freshest, naming the other; a home with no sessions is empty, not
// unread; and a home whose list and records both fail is unread, by name.
//
// What it costs when this fails: an agent on a second account is
// "not started", a session cswap moved is counted twice against the cap,
// or a home that could not be read is skipped without a word.
func TestEveryHomeIsListedAndMerged(t *testing.T) {
	fake(t)
	def := home(t,
		`[{"sessionId":"`+sidHub+`","pid":4101,"cwd":"/acme/home/agents/hub","kind":"interactive","status":"busy","startedAt":1000}]`,
		map[string]string{"4101.json": `{"pid":4101,"procStart":"Tue Oct 20 09:00:00 2026","sessionId":"` + sidHub + `","cwd":"/acme/home/agents/hub","status":"idle","startedAt":1000,"statusUpdatedAt":5000,"version":"2.1.304"}`}, "")
	work := home(t,
		`[{"sessionId":"`+sidB2+`","pid":4303,"cwd":"/acme/home/agents/builder-2","kind":"interactive","status":"idle","startedAt":2000},
		  {"sessionId":"`+sidHub+`","pid":4101,"cwd":"/acme/home/agents/hub","kind":"interactive","status":"waiting","waitingFor":"input needed","startedAt":1000}]`,
		map[string]string{"4101.json": `{"pid":4101,"procStart":"Tue Oct 20 09:00:00 2026","sessionId":"` + sidHub + `","cwd":"/acme/home/agents/hub","status":"waiting","startedAt":1000,"statusUpdatedAt":9000}`}, "")
	personal := home(t, `[]`, nil, "")
	broken := home(t, "", map[string]string{}, "fail")
	if err := os.RemoveAll(filepath.Join(broken, "sessions")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "sessions"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	homes := []Home{{Label: "default", Dir: def}, {Label: "work", Dir: work}, {Label: "personal", Dir: personal}, {Label: "spare", Dir: broken}}
	l := List(context.Background(), nil, proc.Alive, homes)

	if len(l.Reads) != 2 {
		t.Fatalf("%d readings: %+v", len(l.Reads), l.Reads)
	}
	var hub, b2 spec.SessionRead
	for _, rd := range l.Reads {
		switch rd.Record.SessionID {
		case sidHub:
			hub = rd
		case sidB2:
			b2 = rd
		}
	}
	if hub.Home != "work" || !slices.Equal(hub.Also, []string{"default"}) || hub.Record.Status != "waiting" || hub.Record.WaitingFor != "input needed" || hub.Record.StatusUpdatedAt != 9000 || hub.Source != spec.SourceList {
		t.Errorf("the hub, seen in two homes: %+v", hub)
	}
	if hub.Record.ProcStart != "Tue Oct 20 09:00:00 2026" {
		t.Errorf("procStart did not come from the record: %+v", hub.Record)
	}
	if b2.Home != "work" || b2.Record.ProcStart != "" || b2.Err != nil {
		t.Errorf("builder-2, with no record: %+v", b2)
	}
	joined := strings.Join(l.Unread, "\n")
	if !strings.Contains(joined, "spare: claude agents --json") || !strings.Contains(joined, "spare: the session records") || strings.Contains(joined, "personal") {
		t.Errorf("unread: %v", l.Unread)
	}
	if len(l.NoList) != 1 || !strings.HasPrefix(l.NoList[0], "spare: claude agents --json") {
		t.Errorf("only spare's list is unread: %v", l.NoList)
	}
}

// The list fails, so the records answer, marked as records; the records
// are the fallback only, and fill nothing the list holds. A
// selftest plants the mapping of a failed call to idle, which must fail.
func TestWhenTheListFailsTheRecordsAnswer(t *testing.T) {
	fake(t)
	for _, mode := range []string{"fail", "garbage", "huge"} {
		d := home(t, "", map[string]string{"4101.json": `{"pid":4101,"sessionId":"` + sidHub + `","cwd":"/acme/home/agents/hub","status":"busy","startedAt":1000}`}, mode)
		l := List(context.Background(), nil, proc.Alive, []Home{{Label: "default", Dir: d}})
		if len(l.Reads) != 1 || l.Reads[0].Source != spec.SourceRecord || l.Reads[0].Home != "default" || len(l.Unread) != 1 {
			t.Errorf("%s: %+v %v", mode, l.Reads, l.Unread)
		}
		if len(l.NoList) != 1 || l.NoList[0] != l.Unread[0] {
			t.Errorf("%s: the records answer, and the list is still unread: %v", mode, l.NoList)
		}
	}
	// The selftest: an empty list in place of a failed call says "no
	// sessions", and the agent would read as not running. The fallback above
	// must be what tells the two apart.
	d := home(t, "", map[string]string{"4101.json": `{"pid":4101,"sessionId":"` + sidHub + `","cwd":"/x","status":"busy","startedAt":1}`}, "fail")
	planted := func(context.Context, Call) ([]byte, error) { return []byte("[]"), nil }
	if l := List(context.Background(), planted, proc.Alive, []Home{{Label: "default", Dir: d}}); len(l.Reads) != 0 || len(l.Unread) != 0 {
		t.Fatalf("the planted mapping was not what this test thinks: %+v", l)
	}
}

// A record Claude rewrote in place over a longer one keeps the old
// tail after it, and Claude's own list then leaves that session out. The
// record is read for what it says, and kept, as is a record that does not
// read at all, while its process may run; a whole record the list leaves
// out has ended, and so has a torn one whose process is gone.
//
// What it costs when this fails: a hub that runs reads as stopped
// unexpectedly, in status and in the view, and is put before a person as
// needing them.
func TestARecordTheListCouldNotReadIsKept(t *testing.T) {
	fake(t)
	was := proc.StartOf
	t.Cleanup(func() { proc.StartOf = was })
	proc.StartOf = func(pid int) (string, error) {
		if pid == 4104 {
			return "", proc.ErrGone
		}
		return "Mon Oct 19 14:33:50 2026", nil
	}
	torn := `{"pid":%d,"procStart":"Mon Oct 19 14:33:50 2026","sessionId":"` + sidHub + `","cwd":"/acme/home/agents/hub","status":"busy","startedAt":1}}],"waitingFor":"permission prompt"}`
	d := home(t, `[]`, map[string]string{
		"4101.json": fmt.Sprintf(torn, 4101),
		"4102.json": `{"pid":4102,"sessionId":`,
		"4103.json": `{"pid":4103,"sessionId":"` + sidB2 + `","cwd":"/acme/home/agents/builder-2","status":"idle","startedAt":1}`,
		"4104.json": fmt.Sprintf(torn, 4104),
	}, "")
	l := List(context.Background(), nil, proc.Alive, []Home{{Label: "default", Dir: d}})
	if len(l.Reads) != 2 {
		t.Fatalf("%d readings: %+v", len(l.Reads), l.Reads)
	}
	hub, unread := l.Reads[0], l.Reads[1]
	if hub.Err != nil || !hub.Torn || hub.Record.SessionID != sidHub || hub.Record.Status != "busy" || hub.Home != "default" || proc.Alive(hub.Record.PID, hub.Record.ProcStart) != spec.Yes {
		t.Errorf("the torn record: %+v", hub)
	}
	if unread.Err == nil || unread.PID() != 4102 {
		t.Errorf("the record that does not read: %+v", unread)
	}
}

// Twenty requests at once cost one claude per home, and the next within the
// TTL none; a caller that gives up stops waiting without failing the rest.
//
// The cancelled caller leaves a call running past its return, so the test
// waits for it and logs to a folder of its own: a call that outlived the test
// would otherwise run claude under the next test's environment and write
// its line in that test's log.
func TestManyCallersShareOneCall(t *testing.T) {
	fake(t)
	t.Setenv("FAKE_CLAUDE_LOG", filepath.Join(isolate.TempDir(t), "log"))
	var calls atomic.Int32
	var running sync.WaitGroup
	second := make(chan struct{})
	t.Cleanup(func() {
		// The last List below always starts a second call, on a goroutine
		// that may not have run yet: wait for it to count itself in.
		select {
		case <-second:
		case <-time.After(10 * time.Second):
		}
		running.Wait()
	})
	slow := func(ctx context.Context, c Call) ([]byte, error) {
		running.Add(1)
		defer running.Done()
		if calls.Add(1) == 2 {
			close(second)
		}
		time.Sleep(50 * time.Millisecond)
		return Exec(ctx, c)
	}
	d := home(t, `[]`, nil, "")
	now := time.Unix(0, 0)
	var mu sync.Mutex
	l := &Lister{Run: slow, Alive: proc.Alive, Homes: func() []Home { return []Home{{Label: "default", Dir: d}} }, TTL: 2 * time.Second,
		Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now }}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() { defer wg.Done(); _ = l.List(context.Background()) }()
	}
	wg.Wait()
	_ = l.List(context.Background())
	if n := calls.Load(); n != 1 {
		t.Errorf("%d calls for 21 requests", n)
	}
	mu.Lock()
	now = now.Add(3 * time.Second)
	mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := l.List(ctx); len(got.Unread) == 0 {
		t.Errorf("a cancelled caller got %+v", got)
	}
	wg.Wait()
}

// Two processes with one session id are one reading, as one session in
// two homes is, but the second process's record is kept in Procs; the same
// pid seen in two homes is not another process.
//
// What it costs when this fails: a hand-run resume of an agent's session
// shows as one session, and skein resumes into it.
func TestTwoProcessesOfOneSessionAreKept(t *testing.T) {
	rec := func(pid int, home string, at int64) spec.SessionRead {
		return spec.SessionRead{Home: home, Path: fmt.Sprintf("%s/%d.json", home, pid),
			Record: spec.Session{PID: pid, SessionID: "s1", StatusUpdatedAt: at}}
	}
	out := dedupe([]spec.SessionRead{rec(10, "a", 1), rec(20, "a", 3), rec(10, "b", 2), {Record: spec.Session{PID: 30, SessionID: "s2"}}})
	if len(out) != 2 {
		t.Fatalf("readings: %+v", out)
	}
	one := out[0]
	if one.Record.SessionID != "s1" {
		one = out[1]
	}
	if one.Record.PID != 20 || len(one.Procs) != 1 || one.Procs[0].PID != 10 {
		t.Errorf("the freshest is kept, and the other process with it: %+v", one)
	}
}

// A listed session's Remote Control link and version are its record's, since
// the list holds neither, and are "" for one with no record.
//
// What it costs when this fails: a relink is never seen to have worked, so
// skein types into the session three times and calls it unlinked.
func TestAListedSessionsRemoteLinkIsItsRecords(t *testing.T) { //nolint:paralleltest // serial: it sets variables of the process
	fake(t)
	list := `[{"pid":4101,"cwd":"/acme/hub","kind":"interactive","startedAt":1000,"sessionId":"` + sidHub + `","status":"idle"}]`
	for record, want := range map[string]string{
		`{"pid":4101,"sessionId":"` + sidHub + `","cwd":"/acme/hub","status":"idle","startedAt":1000,"version":"2.1.355","bridgeSessionId":"session_x"}`: "2.1.355 session_x",
		`{"pid":4101,"sessionId":"` + sidHub + `","cwd":"/acme/hub","status":"idle","startedAt":1000,"version":"2.1.355","bridgeSessionId":null}`:        "2.1.355 ",
	} {
		d := home(t, list, map[string]string{"4101.json": record}, "")
		l := List(t.Context(), nil, proc.Alive, []Home{{Label: "default", Dir: d}})
		if len(l.Reads) != 1 || l.Reads[0].Record.Version+" "+l.Reads[0].Record.RemoteLink != want {
			t.Errorf("%s: %+v, want %q", record, l.Reads, want)
		}
	}
}
