package edges

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/logx"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// authErr is a callee's error that names its own reason code.
type authErr struct{}

func (authErr) Error() string  { return "401 from the forge" }
func (authErr) Reason() string { return "auth" }

// edgeOf is the spec.Edge an appended event carries in its data.
func edgeOf(t *testing.T, ev event.Event) spec.Edge {
	t.Helper()
	b, err := json.Marshal(ev.Data)
	if err != nil {
		t.Fatal(err)
	}
	var e spec.Edge
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// Call returns what the callee returned, the error the very one it gave,
// and appends one skein.edge event of the call: its kind, its redacted
// target, its start and duration on the clock, the bytes the callee
// counted, and the outcome and reason code its error maps to (7.8).
func TestRecorderCall(t *testing.T) {
	in, out := int64(120), int64(4096)
	boom := errors.New("exit status 1")
	cases := []struct {
		name    string
		target  string
		sent    Sent
		err     error
		want    spec.Outcome
		reason  string
		wantTgt string
	}{
		{name: "ok", target: "https://api.example.com/repos/acme?token=x", sent: Sent{In: &in, Out: &out},
			want: spec.OutcomeOK, wantTgt: "api.example.com"},
		{name: "failure", target: "box:22", err: boom, want: spec.OutcomeFailed, reason: ReasonError, wantTgt: "box"},
		{name: "wrapped timeout", err: fmt.Errorf("gh: %w", context.DeadlineExceeded), want: spec.OutcomeFailed, reason: ReasonTimeout},
		{name: "missing file", target: "/home/someone/acme/x", err: fs.ErrNotExist, want: spec.OutcomeFailed, reason: ReasonNotFound,
			wantTgt: "sha256:"},
		{name: "own reason", err: fmt.Errorf("issue: %w", authErr{}), want: spec.OutcomeFailed, reason: "auth"},
		{name: "not supported", err: fmt.Errorf("box: %w", spec.ErrNotSupported), want: spec.OutcomeFailed, reason: ReasonNotSupported},
		{name: "refused", err: &RefusedError{Reason: "phase"}, want: spec.OutcomeRefused, reason: "phase"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			now := time.Date(2026, 11, 2, 22, 10, 0, 0, time.UTC)
			var got []event.Event
			r := &Recorder{Project: "acme", Now: func() time.Time { return now }, Append: func(e event.Event) error { got = append(got, e); return nil }}
			result := ""
			err := r.Call("forge", "issue", c.target, func() (Sent, error) {
				now = now.Add(250 * time.Millisecond)
				result = "the callee's"
				return c.sent, c.err
			})
			if err != c.err { //nolint:errorlint // the very error, not one like it
				t.Fatalf("Call returned %v, want the callee's %v unchanged", err, c.err)
			}
			if result != "the callee's" {
				t.Errorf("the callee's result is %q", result)
			}
			if len(got) != 1 {
				t.Fatalf("%d events appended, want 1", len(got))
			}
			checkEdge(t, got[0], c.sent, c.want, c.reason, c.wantTgt)
		})
	}
}

// checkEdge holds one appended event to the call it records: its kind, its
// project, the outcome and reason, the fixed start and 250 ms, the
// target as want begins (a digest, or none when want is ""), and the
// bytes the callee counted.
func checkEdge(t *testing.T, ev event.Event, sent Sent, outcome spec.Outcome, reason, want string) {
	t.Helper()
	if ev.Kind != "skein.edge.forge.issue" || ev.Project != "acme" || ev.Src != Src {
		t.Errorf("event is kind %q, project %q, src %q", ev.Kind, ev.Project, ev.Src)
	}
	e := edgeOf(t, ev)
	if e.Outcome != outcome || e.Reason != reason {
		t.Errorf("outcome %q reason %q, want %q %q", e.Outcome, e.Reason, outcome, reason)
	}
	if e.Duration != 250*time.Millisecond || !e.Start.Equal(time.Date(2026, 11, 2, 22, 10, 0, 0, time.UTC)) {
		t.Errorf("start %v duration %v", e.Start, e.Duration)
	}
	if !strings.HasPrefix(e.Target, want) || (want == "" && e.Target != "") || strings.Contains(e.Target, "token") ||
		strings.Contains(e.Target, "ann") {
		t.Errorf("target is %q, want %q", e.Target, want)
	}
	if !samePtr(sent.In, e.BytesIn) || !samePtr(sent.Out, e.BytesOut) {
		t.Errorf("bytes in %v out %v, want the callee's %v %v", e.BytesIn, e.BytesOut, sent.In, sent.Out)
	}
}

// samePtr is whether a and b are both nil, or both hold one value.
func samePtr(a, b *int64) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// A spool that cannot be written never changes what Call returns, the
// callee's nil or its error (R9: a recorder fails open), and is logged
// once while it stays unwritable, and once more when it fails again after
// a write went through.
func TestRecorderFailsOpen(t *testing.T) {
	full := errors.New("no space left on device")
	failing := true
	var log bytes.Buffer
	r := &Recorder{Log: logx.New(&log), Now: func() time.Time { return time.Date(2026, 11, 2, 22, 10, 0, 0, time.UTC) },
		Append: func(event.Event) error {
			if failing {
				return full
			}
			return nil
		}}
	boom := errors.New("exit status 1")
	for i, want := range []error{nil, boom, nil} {
		if err := r.Call("proc", "list", "", func() (Sent, error) { return Sent{}, want }); err != want { //nolint:errorlint // the very error
			t.Fatalf("call %d returned %v, want the callee's %v", i, err, want)
		}
	}
	if n := strings.Count(log.String(), "\n"); n != 1 || !strings.Contains(log.String(), "skein.edge.proc.list") ||
		!strings.Contains(log.String(), "no space left") {
		t.Fatalf("three calls on an unwritable spool logged %d lines, want 1 naming the kind and the error:\n%s", n, log.String())
	}
	failing = false
	if err := r.Call("proc", "list", "", func() (Sent, error) { return Sent{}, nil }); err != nil {
		t.Fatal(err)
	}
	failing = true
	if err := r.Call("proc", "list", "", func() (Sent, error) { return Sent{}, nil }); err != nil {
		t.Fatalf("a failed append after a good one returned %v", err)
	}
	if n := strings.Count(log.String(), "\n"); n != 2 {
		t.Errorf("a spool that failed again after a write logged %d lines in all, want 2", n)
	}
}

// A Recorder the wiring gave no Append refuses each event and says so once,
// while the call itself is made.
//
// What it costs when this fails: a program that was never wired records
// nothing, and nobody is told.
func TestRecorderWithNoAppendRefusesAndLogs(t *testing.T) {
	t.Parallel()
	var log strings.Builder
	r := &Recorder{Log: logx.New(&log)}
	ran := 0
	for range 2 {
		if err := r.Call("machine", "memory", "", func() (Sent, error) { ran++; return Sent{}, nil }); err != nil {
			t.Fatal(err)
		}
	}
	if ran != 2 || strings.Count(log.String(), "no record to write to") != 1 {
		t.Errorf("%d calls ran and the log is %q, want 2 and one line saying there is no record", ran, log.String())
	}
}

// A call the adapter does not support is failed with a reason code of its
// own, not_supported, bare or wrapped; a Reasoned error still names its own
// reason first, and the other mappings are as they were.
//
// What it costs when this fails: skein edges counts a launcher that cannot
// do a thing among the outside world's errors, and the person chasing an
// error rate chases a call that was never made.
func TestANotSupportedCallHasItsOwnReason(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		reason string
	}{
		{"bare", spec.ErrNotSupported, ReasonNotSupported},
		{"wrapped", fmt.Errorf("superset: open: %w", spec.ErrNotSupported), ReasonNotSupported},
		{"its own reason first", fmt.Errorf("%w: %w", authErr{}, spec.ErrNotSupported), "auth"},
		{"a missing file", fs.ErrNotExist, ReasonNotFound},
		{"a timeout", context.DeadlineExceeded, ReasonTimeout},
		{"anything else", errors.New("boom"), ReasonError},
	} {
		if out, reason := Outcome(c.err); out != spec.OutcomeFailed || reason != c.reason {
			t.Errorf("%s: %s, %q, want failed, %q", c.name, out, reason, c.reason)
		}
	}
}

// With Every set, the ok calls that return fast are counted in memory and
// become one sum event a kind at Flush, its data's count their number; an
// error and a slow call are each their own event.
//
// What it costs when this fails: a fleet's worker writes a machine event
// for each read it asks the Engine, about a gigabyte of rows a day.
func TestOkCallsAreCountedAndOnlyTheOddOnesAreEvents(t *testing.T) {
	t.Parallel()
	var got []event.Event
	clock := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r := &Recorder{Every: time.Hour, Now: func() time.Time { return clock },
		Append: func(e event.Event) error { got = append(got, e); return nil }}
	ok := func() (Sent, error) { clock = clock.Add(time.Millisecond); return Sent{}, nil }
	for range 1000 {
		if err := r.Call("engineclient", "instance-read", "acme", ok); err != nil {
			t.Fatal(err)
		}
	}
	_ = r.Call("engineclient", "instance-read", "acme", func() (Sent, error) { return Sent{}, errors.New("down") })
	_ = r.Call("engineclient", "instance-read", "acme", func() (Sent, error) { clock = clock.Add(5 * time.Second); return Sent{}, nil })
	if len(got) != 2 {
		t.Fatalf("%d events before the flush, want the failed call's and the slow call's", len(got))
	}
	r.Flush()
	if len(got) != 3 {
		t.Fatalf("%d events after the flush, want one sum more", len(got))
	}
	sum := got[2]
	if sum.Kind != spec.Kind("engineclient", "instance-read") || sum.Data["count"] != int64(1000) || edgeOf(t, sum).Outcome != spec.OutcomeOK {
		t.Errorf("the sum event is %s %v, want the 1000 ok calls", sum.Kind, sum.Data)
	}
	if d := edgeOf(t, sum).Duration; d != time.Second {
		t.Errorf("the sum's duration is %v, want the calls' total, 1s", d)
	}
	r.Flush()
	if len(got) != 3 {
		t.Errorf("a second flush appended %d events, want none", len(got)-3)
	}
}

// A call that fails again and again is one event at its first failure and
// one sum of the rest a flush, by reason; a new reason is its own event.
//
// What it costs when this fails: a worker whose read fails every second
// writes a machine event for each, about 3,000 rows an hour a fleet, which
// the machine's database keeps.
func TestARepeatedFailureIsSummedAfterItsFirstEvent(t *testing.T) {
	t.Parallel()
	var got []event.Event
	clock := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r := &Recorder{Every: time.Hour, Now: func() time.Time { return clock },
		Append: func(e event.Event) error { got = append(got, e); return nil }}
	down := func() (Sent, error) { clock = clock.Add(time.Millisecond); return Sent{}, errors.New("down") }
	for range 60 {
		_ = r.Call("engineclient", "binding-read", "acme", down)
	}
	_ = r.Call("engineclient", "binding-read", "acme", func() (Sent, error) { return Sent{}, context.DeadlineExceeded })
	if len(got) != 2 {
		t.Fatalf("%d events before the flush, want the first failure's and the new reason's", len(got))
	}
	first, other := edgeOf(t, got[0]), edgeOf(t, got[1])
	if first.Outcome != spec.OutcomeFailed || first.Reason == other.Reason {
		t.Fatalf("the two events are %v/%s and %v/%s, want two failures of two reasons", first.Outcome, first.Reason, other.Outcome, other.Reason)
	}
	r.Flush()
	if len(got) != 3 {
		t.Fatalf("%d events after the flush, want one sum more", len(got))
	}
	sum := edgeOf(t, got[2])
	if got[2].Data["count"] != int64(59) || sum.Outcome != spec.OutcomeFailed || sum.Reason != first.Reason {
		t.Errorf("the sum is %v %s count %v, want the other 59 failures of %s", sum.Outcome, sum.Reason, got[2].Data["count"], first.Reason)
	}
	_ = r.Call("engineclient", "binding-read", "acme", down)
	if len(got) != 4 {
		t.Errorf("the first failure after a flush made %d events, want its own", len(got)-3)
	}
}

// A process that counts calls and then makes none still sends its sums
// within Every, not at a next call or its exit.
//
// What it costs when this fails: the Engine's last minute of edges is not
// in its database until a call that may never come.
func TestSumsAreSentWithoutAnotherCall(t *testing.T) {
	t.Parallel()
	sent := make(chan spec.SpoolEvent, 4)
	r := &Recorder{Every: 20 * time.Millisecond, Append: func(e spec.SpoolEvent) error {
		sent <- e
		return nil
	}}
	for range 3 {
		if err := r.Call("tmux", "list", "", func() (Sent, error) { return Sent{}, nil }); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case e := <-sent:
		if fmt.Sprint(e.Data["count"]) != "3" {
			t.Errorf("the timer's sum is %+v, want a count of 3", e.Data)
		}
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
}

// A Flush returns only after a flush already under way, the timer's, has
// appended its sums, so the program's exit sends them before it ends.
//
// What it costs when this fails: a command that ends as its timer fires
// (Every after its first counted call) exits while the timer still appends
// its sums, and every ok call it made is in no record: drain 64's start lost
// its new-session, its probe and its lists (TestEveryFakeCallIsAnEdge).
func TestFlushWaitsForTheTimersSums(t *testing.T) {
	t.Parallel()
	entered, gate := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	appended := 0
	r := &Recorder{Every: 20 * time.Millisecond, Append: func(spec.SpoolEvent) error {
		once.Do(func() { close(entered) })
		<-gate // the timer's flush is held here, inside its first append
		mu.Lock()
		appended++
		mu.Unlock()
		return nil
	}}
	for _, op := range []string{"list", "start"} {
		if err := r.Call("tmux", op, "", func() (Sent, error) { return Sent{}, nil }); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-entered:
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	flushed := make(chan int, 1)
	go func() {
		r.Flush() // the program's exit
		mu.Lock()
		defer mu.Unlock()
		flushed <- appended
	}()
	select {
	case n := <-flushed:
		t.Fatalf("Flush returned with %d of the timer's 2 sums appended, while it was still appending them", n)
	case <-time.After(50 * time.Millisecond):
	}
	close(gate)
	if n := <-flushed; n != 2 {
		t.Errorf("Flush returned with %d of the timer's 2 sums appended, want both", n)
	}
}
