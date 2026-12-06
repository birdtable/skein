package spool

import (
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/oklog/ulid/v2"

	"github.com/birdtable/skein/internal/kernel/paths"
)

var at = time.Date(2026, 10, 21, 8, 14, 3, 0, time.UTC)

// landTries is how many times appendLanding tries one line: enough that a
// writer starved on a loaded machine lands, few enough that a lock held for
// good fails the test rather than its timeout.
const landTries = 30

// appendLanding is Append of e, tried again while the wait for the day
// file's lock runs out, which drops the line whole: the timeouts it took,
// and the last error. The wait stays appendWait, a hook's (#3609).
func appendLanding(d paths.Dirs, e Event) (timedOut int, err error) {
	for range landTries {
		if err = Append(d, e); !errors.Is(err, context.DeadlineExceeded) {
			return timedOut, err
		}
		timedOut++
	}
	return timedOut, err
}

// An append whose wait for the day file's lock runs out writes nothing and
// says so, and the same line tried once the lock is let go lands once: what
// appendLanding counts on, shown with the lock held on purpose, not by load.
//
// What it costs when this fails: a hook that times out leaves half a line or
// a line its caller tries again, and the spool counts an event twice.
func TestATimedOutAppendWritesNothing(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	first := Event{Project: "acme", Agent: "hub", Kind: TurnStart, Src: "hook", TS: at}
	if err := Append(hereDirs(t), first); err != nil {
		t.Fatal(err)
	}
	dir, err := Dir(hereDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	held, err := lock.Take(Day(dir, at), "")
	if err != nil {
		t.Fatal(err)
	}
	second := Event{Project: "acme", Agent: "hub", Kind: TurnEnd, Src: "hook", TS: at.Add(time.Second)}
	if err := Append(hereDirs(t), second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("an append under a held lock: %v, want the wait run out", err)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	if n, err := appendLanding(hereDirs(t), second); err != nil || n != 0 {
		t.Fatalf("the line tried again: %d timeouts, %v", n, err)
	}
	r, err := Between(hereDirs(t), "acme", at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(r.Events) != 2 || r.Torn != 0 || r.Events[1].Kind != TurnEnd {
		t.Fatalf("%d events, %d torn, %v: want the first and the second once each", len(r.Events), r.Torn, err)
	}
}

// Many writers append to one day's file and every line parses, with the
// count exact, the file 0600 and its folders 0700. An append whose wait for
// the day file's lock runs out is tried again, as its line was dropped whole
// (TestATimedOutAppendWritesNothing): twenty writers polling one lock on a
// loaded machine can starve one past appendWait, and the count then still
// proves that no timed-out append wrote a line or a part of one (#3609).
//
// What it costs when this fails: two hooks firing together tear each
// other's lines, and the watch reads a working agent as silent.
func TestManyWritersAppendWholeLines(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	d := hereDirs(t)
	var wg sync.WaitGroup
	var timedOut atomic.Int64
	for w := range 20 {
		wg.Go(func() {
			for i := range 50 {
				e := Event{Project: "acme", Agent: "builder-2", Kind: ToolBefore, Src: "hook", TS: at.Add(time.Duration(w*50+i) * time.Millisecond),
					Data: map[string]any{"tool": "Bash", "target": strings.Repeat("x", 100)}}
				n, err := appendLanding(d, e)
				timedOut.Add(int64(n))
				if err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if n := timedOut.Load(); n > 0 {
		t.Logf("%d appends ran out of their wait and were tried again", n)
	}
	r, err := Between(hereDirs(t), "acme", at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(r.Events) != 1000 || r.Torn != 0 {
		t.Fatalf("%d events, %d torn, %v", len(r.Events), r.Torn, err)
	}
	dir, _ := Dir(hereDirs(t), "acme")
	st, _ := os.Stat(Day(dir, at))
	if st.Mode().Perm() != 0o600 {
		t.Errorf("the day file is %v", st.Mode().Perm())
	}
	for d := dir; d != os.Getenv("XDG_STATE_HOME"); d = filepath.Dir(d) {
		if st, _ := os.Stat(d); st.Mode().Perm() != 0o700 {
			t.Errorf("%s is %v", d, st.Mode().Perm())
		}
	}
	if len(r.Of("builder-2")) != 1000 || len(r.Of("hub")) != 0 {
		t.Error("Of does not keep to its agent")
	}
	if r.Events[0].ID >= r.Events[999].ID {
		t.Errorf("ids do not sort by time: %s %s", r.Events[0].ID, r.Events[999].ID)
	}
}

// A torn line, a line of a later schema and a day compressed on close are
// each read as what they are, and a span crosses days.
func TestTornLaterAndCompressedDays(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := Append(hereDirs(t), Event{Project: "acme", Agent: "hub", Kind: TurnStart, Src: "hook", TS: at}); err != nil {
		t.Fatal(err)
	}
	dir, _ := Dir(hereDirs(t), "acme")
	f, _ := os.OpenFile(Day(dir, at), os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(`{"v":2,"kind":"x","ts":"2026-10-21T09:00:00Z"}` + "\n" + `{"v":1,"kind":"turn.e`)
	_ = f.Close()
	prev := at.Add(-24 * time.Hour)
	line, _ := Encode(Event{V: 1, ID: NewID(prev), Project: "acme", Agent: "hub", Kind: TurnEnd, Src: "hook", TS: prev, Data: map[string]any{"new_key": 1}})
	g, _ := os.Create(Day(dir, prev) + ".gz")
	zw := gzip.NewWriter(g)
	_, _ = zw.Write(line)
	_ = zw.Close()
	_ = g.Close()
	r, err := Between(hereDirs(t), "acme", prev.Add(-time.Minute), at.Add(time.Hour))
	if err != nil || len(r.Events) != 2 || r.Torn != 1 || r.Later != 1 || len(r.Unread) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if r.Events[0].Kind != TurnEnd || r.Events[1].Kind != TurnStart {
		t.Errorf("not oldest first: %v", r.Events)
	}
	_ = os.WriteFile(Day(dir, at.Add(24*time.Hour)), nil, 0o000)
	r, _ = Between(hereDirs(t), "acme", at, at.Add(25*time.Hour))
	if os.Getuid() != 0 && len(r.Unread) != 1 {
		t.Errorf("an unreadable day is unread, never empty: %+v", r)
	}
	if _, err := Between(hereDirs(t), "Not A Project", at, at); err == nil {
		t.Error("a name that is not a project's read a folder")
	}
}

// An event too large for a line keeps its keys and loses only its long
// strings' ends; one that cannot fit is refused.
func TestALargeEventIsCutToALine(t *testing.T) {
	big := strings.Repeat("é", 20_000)
	b, err := Encode(Event{V: 1, ID: "x", TS: at, Project: "acme", Kind: MessageSent, Src: "hook", Data: map[string]any{"text": big, "to": "hub"}})
	if err != nil || len(b) > MaxLine || !strings.Contains(string(b), `"to":"hub"`) || !strings.Contains(string(b), "[cut]") {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
	e, err := Parse(b)
	if err != nil || e.Str("to") != "hub" || e.Str("nope") != "" {
		t.Errorf("%+v %v", e, err)
	}
	many := map[string]any{}
	for i := range 2000 {
		many[strings.Repeat("k", 10)+string(rune('a'+i%26))+strings.Repeat("z", i%50)+NewID(at)] = 1
	}
	if _, err := Encode(Event{V: 1, Kind: "x", TS: at, Data: many}); err == nil {
		t.Error("an event of 2,000 keys was written as one line")
	}
	if _, err := Parse([]byte(`{"v":1}`)); err == nil {
		t.Error("a line with no kind parsed")
	}
}

// An event may carry the step it belongs to, which goes
// out and comes back as it was, and a v1 line written before the key was
// added reads as it did, with no step (an optional key bumps no v).
//
// What it costs when this fails: a hook event joins no turn, or every
// spool file written before the key stops reading.
func TestStepField(t *testing.T) {
	b, err := Encode(Event{Project: "acme", Kind: ToolBefore, Src: "hook", TS: at, V: Version, Step: "msg_01"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"step":"msg_01"`) {
		t.Errorf("the line holds no step: %s", b)
	}
	if e, err := Parse(b); err != nil || e.Step != "msg_01" {
		t.Errorf("read back: %+v %v", e, err)
	}
	old := `{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","project":"acme","kind":"tool.before","src":"hook","data":{"tool":"Bash"}}`
	if e, err := Parse([]byte(old)); err != nil || e.Step != "" || e.Str("tool") != "Bash" {
		t.Errorf("a v1 line without a step: %+v %v", e, err)
	}
	if b, _ := Encode(Event{Project: "acme", Kind: ToolBefore, Src: "hook", TS: at, V: Version}); strings.Contains(string(b), `"step"`) {
		t.Errorf("an event with no step writes one: %s", b)
	}
}

// An event may carry the run it is part of and the
// config version that run started on, so a fact knows its version with no
// join (principle 7). Both go out and come back as they were, and a v1
// line written before them reads as it did, with both empty.
//
// What it costs when this fails: a fact is read against the wrong
// config, or every spool file written before the keys stops reading.
func TestEnvelopeRunAndConfig(t *testing.T) {
	b, err := Encode(Event{Project: "acme", Kind: ToolBefore, Src: "hook", TS: at, V: Version, RunID: "run-7", ConfigVer: "cfg-3"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"run_id":"run-7"`) || !strings.Contains(string(b), `"config_version":"cfg-3"`) {
		t.Errorf("the line holds no run or config version: %s", b)
	}
	if e, err := Parse(b); err != nil || e.RunID != "run-7" || e.ConfigVer != "cfg-3" {
		t.Errorf("read back: %+v %v", e, err)
	}
	old := `{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","project":"acme","kind":"tool.before","src":"hook","data":{"tool":"Bash"}}`
	if e, err := Parse([]byte(old)); err != nil || e.RunID != "" || e.ConfigVer != "" || e.Str("tool") != "Bash" {
		t.Errorf("a v1 line without them: %+v %v", e, err)
	}
	if b, _ := Encode(Event{Project: "acme", Kind: ToolBefore, Src: "hook", TS: at, V: Version}); strings.Contains(string(b), `"run_id"`) || strings.Contains(string(b), `"config_version"`) {
		t.Errorf("an event with neither writes them: %s", b)
	}
}

// Ids are ULIDs, 26 characters of Crockford's base32 that sort by their
// time and parse back with oklog's ulid.Parse to it: the form every spool line carries.
func TestIDsSortByTime(t *testing.T) {
	a, b := NewID(at), NewID(at.Add(time.Millisecond))
	if len(a) != 26 || a >= b || strings.ContainsAny(a, "ILOU") {
		t.Errorf("%s %s", a, b)
	}
	if id, err := ulid.Parse(a); err != nil || !ulid.Time(id.Time()).Equal(at.Truncate(time.Millisecond)) {
		t.Errorf("%s parses to %v, %v, want %v", a, ulid.Time(id.Time()), err, at)
	}
	if NewID(time.Unix(0, 0))[:10] != "0000000000" {
		t.Errorf("the epoch's id: %s", NewID(time.Unix(0, 0)))
	}
}

// Parse never panics, what it accepts encodes again, and a blob it reads
// has a size a blob could have.
func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","project":"acme","kind":"tool.before","src":"hook","data":{"tool":"Bash"}}`))
	f.Add([]byte(`{"v":2}`))
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","machine":7,"kind":"tool.before","src":"hook"}`))
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","machine":"box","kind":"tool.before","src":"hook"}`))
	f.Add([]byte(`{`))
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-11-04T03:00:00Z","project":"acme","kind":"tool.after","src":"hook","data_blob":"` + strings.Repeat("ab", 32) + `","data_bytes":-20013}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := Parse(b)
		if err != nil {
			return
		}
		if (e.DataBlob != "") != (e.DataBytes > 0) || e.DataBytes < 0 || e.DataBytes > MaxBlob {
			t.Errorf("Parse read a blob of %d bytes under %q", e.DataBytes, e.DataBlob)
		}
		if _, err := Encode(e); err != nil && !strings.Contains(err.Error(), "does not fit") {
			t.Errorf("a parsed event does not encode: %v", err)
		}
	})
}

// hereDirs is the folders under the state folder the test set in
// XDG_STATE_HOME, where it reads back what it wrote (#3455).
func hereDirs(t testing.TB) paths.Dirs {
	t.Helper()
	x := os.Getenv("XDG_STATE_HOME")
	if x == "" {
		t.Fatal("the test set no XDG_STATE_HOME")
	}
	return paths.Dirs{State: filepath.Join(x, "skein")}
}
