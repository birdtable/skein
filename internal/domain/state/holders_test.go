package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The live processes that hold a session id are found among the
// readings and the other processes dedupe folded into them; a dead pid, a
// record that could not be read and another session are not holders.
//
// What it costs when this fails: a hand-run resume of an agent's session is
// not seen, and skein resumes into it.
func TestHoldersAreTheLiveProcessesOfASession(t *testing.T) {
	alive := func(pid int, _ string) spec.Tri {
		if pid == 9 {
			return spec.No
		}
		return spec.Yes
	}
	rec := func(pid int, id string) spec.Session {
		return spec.Session{PID: pid, SessionID: id, ProcStart: "t", StartedAt: 1792500000000}
	}
	reads := []spec.SessionRead{
		{Record: rec(30, "s1"), Procs: []spec.Session{rec(20, "s1"), rec(9, "s1"), rec(30, "s1")}},
		{Record: rec(10, "s2")},
		{Err: os.ErrInvalid},
	}
	hs := Holders(reads, "s1", alive)
	if len(hs) != 2 || hs[0].PID != 20 || hs[1].PID != 30 || hs[0].Started.IsZero() {
		t.Fatalf("holders: %+v", hs)
	}
	if got := contract.Several(hs); got != "session held by 2 processes: pids 20, 30" {
		t.Errorf("note: %q", got)
	}
	if o := contract.Others(hs, 30, false); len(o) != 1 || o[0].PID != 20 || len(hs) != 2 {
		t.Errorf("others: %+v of %+v", o, hs)
	}
	// no own pid known: a lone holder may be the agent itself, two are not,
	// and with the agent's own process gone every holder is another's
	if len(contract.Others(hs[:1], 0, false)) != 0 || len(contract.Others(hs, 0, false)) != 2 || len(contract.Others(hs[:1], 0, true)) != 1 {
		t.Errorf("others of an unbound agent: %+v", contract.Others(hs, 0, false))
	}
	if contract.Several(Holders(reads, "s2", alive)) != "" || Holders(reads, "", alive) != nil {
		t.Error("one process, or no session, is not several")
	}
}

// What could not be read of a session's own records is said, and what
// belongs to another session or to none is not; a pid whose liveness could
// not be read is unread, not a holder.
//
// What it costs when this fails: a torn record of the session lets a resume
// through, or one unreadable file of another session refuses every resume.
func TestHoldersSayWhatTheyCouldNotRead(t *testing.T) {
	alive := func(pid int, _ string) spec.Tri {
		if pid == 7 {
			return spec.Unread
		}
		return spec.Yes
	}
	rec := func(pid int) spec.Session { return spec.Session{PID: pid, SessionID: "s1", ProcStart: "t"} }
	reads := []spec.SessionRead{
		{Record: rec(7)},
		{Path: "/sessions/41.json", Record: spec.Session{SessionID: "s1"}, Err: os.ErrInvalid},
		{Path: "/sessions/42.json", Record: spec.Session{SessionID: "s9"}, Err: os.ErrInvalid},
		{Path: "/sessions/43.json", Err: os.ErrInvalid},
	}
	hs, unread := HoldersRead(reads, "s1", alive)
	if len(hs) != 0 || len(unread) != 2 || !strings.Contains(unread[0], "pid 7") || !strings.Contains(unread[1], "41.json") {
		t.Errorf("holders %+v, unread %q", hs, unread)
	}
	if hs, unread := HoldersRead(reads[2:], "s1", alive); len(hs) != 0 || len(unread) != 0 {
		t.Errorf("another session's unreadable files are not this one's: %+v %q", hs, unread)
	}
}

// Claude names a record file for its pid, not its session, so a
// record counts as the session it names whatever its file is called, and a
// record naming none counts for none.
//
// What it costs when this fails: a file called for another session holds
// this one and a resume goes through, or a torn file with this session's id
// in its name refuses every resume of it.
func TestHoldersKeyARecordByTheSessionItNames(t *testing.T) {
	alive := func(int, string) spec.Tri { return spec.Yes }
	rec := func(pid int, id string) spec.Session { return spec.Session{PID: pid, SessionID: id, ProcStart: "t"} }
	reads := []spec.SessionRead{
		{Path: "/sessions/s2.json", Record: rec(11, "s1")}, // named for another, holds s1
		{Path: "/sessions/s1.json", Record: rec(12, "s2")}, // named for s1, holds s2
		{Path: "/sessions/13.json", Record: rec(13, "")},   // names none
		{Path: "/sessions/s1.json", Err: os.ErrInvalid},    // torn: says nothing of whose
	}
	hs, unread := HoldersRead(reads, "s1", alive)
	if len(hs) != 1 || hs[0].PID != 11 || len(unread) != 0 {
		t.Errorf("holders of s1 %+v, unread %q", hs, unread)
	}
	if hs := Holders(reads, "s2", alive); len(hs) != 1 || hs[0].PID != 12 {
		t.Errorf("holders of s2 %+v", hs)
	}
}

// A session a second process holds names that process by its pid and
// its start in UTC, apart from the agent's own, and never says a thing to
// do. With the agent's own pid unknown it cannot tell which is which and
// counts instead; with one process or none, or with the agent's own gone, it
// says nothing.
//
// What it costs when this fails: the lead is told "2 agents are named hub"
// and cannot tell which of the two is the stray.
func TestASecondProcessOnASessionIsNamedApartFromTheAgentsOwn(t *testing.T) {
	at := time.UnixMilli(1792500000000)
	own, stray, other := contract.Holder{PID: 41, Started: at}, contract.Holder{PID: 52, Started: at.Add(time.Hour)}, contract.Holder{PID: 63}
	for name, c := range map[string]struct {
		hs   []contract.Holder
		own  int
		want string
	}{
		"a stray beside the agent": {[]contract.Holder{own, stray}, 41, "its session is also held by pid 52, since 13:40Z, a process skein did not bind to it"},
		"two strays":               {[]contract.Holder{own, stray, other}, 41, "its session is also held by pid 52, since 13:40Z; pid 63, processes skein did not bind to it"},
		"the agent's own is gone":  {[]contract.Holder{stray}, 41, ""}, // the holder that waits it out is withOutside's to name
		"its own pid unknown":      {[]contract.Holder{own, stray}, 0, "session held by 2 processes: pids 41, 52"},
		"only the agent's own":     {[]contract.Holder{own}, 41, ""},
		"nothing":                  {nil, 41, ""},
	} {
		if got := contract.Outside(c.hs, c.own); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Two homes whose sessions/ link to one folder show one record twice;
// it is one record, one holder, and an unreadable one is said once.
//
// What it costs when this fails: a session shared by two homes reads as held
// by two, and a resume is refused.
func TestHomesSharingSessionsShowOneRecordOnce(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "shared")
	for _, d := range []string{shared, filepath.Join(root, "work"), filepath.Join(root, "home")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range []string{"work", "home"} {
		if err := os.Symlink(shared, filepath.Join(root, h, "sessions")); err != nil {
			t.Fatal(err)
		}
	}
	rec := filepath.Join(shared, "41.json")
	if err := os.WriteFile(rec, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(shared, "s1-torn.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	alive := func(int, string) spec.Tri { return spec.Yes }
	s := spec.Session{PID: 41, SessionID: "s1", ProcStart: "t"}
	via := func(h, f string) string { return filepath.Join(root, h, "sessions", filepath.Base(f)) }
	reads := []spec.SessionRead{
		{Path: via("work", rec), Record: s},
		{Path: via("home", rec), Record: s},
		{Path: via("work", bad), Record: s, Err: os.ErrInvalid},
		{Path: via("home", bad), Record: s, Err: os.ErrInvalid},
	}
	hs, unread := HoldersRead(reads, "s1", alive)
	if len(hs) != 1 || hs[0].PID != 41 || len(unread) != 1 {
		t.Errorf("holders %+v unread %v", hs, unread)
	}
}

// As a start launches, the agent runs where a live process
// holds its session, by its record or by a command line skein never wrote a
// record for, or where a live record names it in its own folder. A name on a
// command line alone, another folder's record of the name, and a dead pid
// are not it.
//
// What it costs when this fails: a queued start, or a wake, launches a second
// session of one name, or a second process on one transcript.
func TestRunningIsTheAgentsLiveSessionWhoeverStartedIt(t *testing.T) {
	t.Parallel()
	alive := func(pid int, _ string) spec.Tri {
		switch pid {
		case 9:
			return spec.No
		case 8:
			return spec.Unread
		}
		return spec.Yes
	}
	dir := t.TempDir()
	reads := []spec.SessionRead{
		{Record: spec.Session{PID: 30, SessionID: "s0", Name: "hub", Cwd: dir, StartedAt: 1792500000000}},
		{Record: spec.Session{PID: 31, SessionID: "s3", Name: "hub", Cwd: "/elsewhere"}},
		{Record: spec.Session{PID: 9, SessionID: "s4", Name: "hub", Cwd: dir}},
	}
	claims := []spec.Session{{PID: 79564, SessionID: "s1"}, {PID: 77, Name: "hub"}, {PID: 78, SessionID: "s2"}}
	hs, unread := Running(reads, claims, Seat{"hub", dir, "s1"}, alive, nil)
	if len(unread) != 0 || len(hs) != 2 || hs[0].PID != 30 || hs[1].PID != 79564 || hs[0].Started.IsZero() {
		t.Fatalf("running: %+v, unread %v", hs, unread)
	}
	if hs, _ := Running(nil, claims, Seat{"hub", dir, ""}, alive, nil); len(hs) != 0 {
		t.Errorf("a fresh start with no session matched %+v", hs)
	}
	reads = append(reads, spec.SessionRead{Record: spec.Session{PID: 8, Name: "hub", Cwd: dir}})
	if _, unread := Running(reads, nil, Seat{"hub", dir, ""}, alive, nil); len(unread) != 1 || !strings.Contains(unread[0], "pid 8") {
		t.Errorf("an unread liveness: %v", unread)
	}
}
