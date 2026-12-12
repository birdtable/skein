//go:build cgo

package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An event is one row, found by its id: put twice it is still one row and
// keeps what the first put wrote, every key read is in its column, and a key
// left unread is NULL.
//
// What it costs when this fails: a hook that sends its event again counts it
// twice, or a reader takes an unread process for pid 0.
func TestAnEventPutTwiceIsOneRow(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	full := spec.SpoolEvent{
		ID: "e1", TS: at0(t), Project: "acme", Machine: "box", Agent: "hub", StartID: "st1", InstanceOf: "builder",
		Runtime: &spec.SpoolRuntime{Name: "claude", Version: "2.1"}, Session: "s1", Step: "p1", RunID: "r1",
		ConfigVer: "c1", Proc: &spec.SpoolProc{PID: 41, Start: "then"}, Cwd: "/work", Kind: "stop", Src: "hook",
		Native: "Stop", Data: map[string]any{"tool": "Bash"},
	}
	payload := []byte(`{"out":"` + strings.Repeat("x", 9000) + `"}`)
	full.DataBlob, full.DataBytes = digestOf(payload), len(payload)
	again := full
	again.Kind = "other"
	bare := spec.SpoolEvent{ID: "e2", TS: at0(t), Project: "acme", Kind: "stop", Src: "hook"}
	for _, e := range []spec.SpoolEvent{full, again, bare} {
		var p []byte
		if e.DataBlob != "" {
			p = payload
		}
		if err := w.PutEvent(ctx, e, p); err != nil {
			t.Fatal(err)
		}
	}
	const row = `SELECT concat_ws(' ', kind, machine, agent, start_id, instance_of, runtime, runtime_version,
		session_id, step_id, run_id, config_version_id, pid, pid_start, cwd, src, native, fields::VARCHAR,
		data_digest, data_bytes, project) FROM events WHERE id = ?`
	for id, want := range map[string]string{
		"e1": `stop box hub st1 builder claude 2.1 s1 p1 r1 c1 41 then /work hook Stop {"tool":"Bash"} ` + full.DataBlob + ` 9010 acme`,
		"e2": "stop hook acme", // concat_ws leaves a NULL out
	} {
		var got string
		if err := w.s.db.QueryRowContext(ctx, row, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s reads back %q (%v), want %q", id, got, err, want)
		}
	}
	var n int
	var at sql.NullTime
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*), max("at") FROM events`).Scan(&n, &at); err != nil || n != 2 || !at.Time.Equal(at0(t)) {
		t.Errorf("events holds %d rows, the latest at %v (%v), want 2 at %v", n, at.Time, err, at0(t))
	}
}

// An event that is not a whole row is refused, saying what it lacks, and
// nothing is written.
//
// What it costs when this fails: a row no reader can find again, or data cut
// short and read as all there was.
func TestAnEventThatIsNotARowIsRefused(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	whole := spec.SpoolEvent{ID: "e1", TS: at0(t), Project: "acme", Kind: "stop", Src: "hook"}
	for want, spoil := range map[string]func(*spec.SpoolEvent){
		"has no id":       func(e *spec.SpoolEvent) { e.ID = "" },
		"has no time":     func(e *spec.SpoolEvent) { e.TS = time.Time{} },
		"project":         func(e *spec.SpoolEvent) { e.Project = "" },
		"names no kind":   func(e *spec.SpoolEvent) { e.Kind = "" },
		"and a row holds": func(e *spec.SpoolEvent) { e.Data = map[string]any{"out": strings.Repeat("x", maxFields)} },
	} {
		e := whole
		spoil(&e)
		if err := w.PutEvent(ctx, e, nil); !errors.Is(err, spec.ErrRefusedRow) || !strings.Contains(err.Error(), want) {
			t.Errorf("put %+.80v: %v, want spec.ErrRefusedRow saying %q", e.ID, err, want)
		}
	}
	var n int
	if err := w.s.db.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&n); err != nil || n != 0 {
		t.Errorf("events holds %d rows (%v), want none", n, err)
	}
}

// digestOf is b's sha256 in lower-case hex, as an event names its content.
func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// An event's payload is one row of content, found by its sha256, written in
// the event's transaction: two events with the same payload, each put twice,
// are two event rows and one content row, whose bytes hash to the digest
// both events name. A payload that is not the one its event names is
// refused before the transaction, and an event that fails in its
// transaction leaves no content behind.
//
// What it costs when this fails: a payload is kept once per event and the
// database grows with every copy; content no event names is kept; or an
// event names content no row holds, and its data is lost.
func TestAnEventsPayloadIsOneRowOfContentInItsTransaction(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	payload := []byte(`{"out":"` + strings.Repeat("y", 10000) + `"}`)
	named := func(id string) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: at0(t), Project: "acme", Kind: "stop", Src: "hook",
			DataBlob: digestOf(payload), DataBytes: len(payload)}
	}
	for _, id := range []string{"e1", "e1", "e2", "e2"} {
		if err := w.PutEvent(ctx, named(id), payload); err != nil {
			t.Fatal(err)
		}
	}
	var events, rows int
	var b []byte
	if err := w.s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM events WHERE data_digest = ?),
		(SELECT count(*) FROM content), (SELECT bytes FROM content WHERE digest = ?)`,
		digestOf(payload), digestOf(payload)).Scan(&events, &rows, &b); err != nil {
		t.Fatal(err)
	}
	if events != 2 || rows != 1 || digestOf(b) != digestOf(payload) {
		t.Errorf("%d events name the content, %d content rows, bytes hashing to %s; want 2, 1 and %s",
			events, rows, digestOf(b), digestOf(payload))
	}

	other := []byte(`{"out":"z"}`)
	for want, put := range map[string]func() error{
		"hashes to": func() error {
			e := named("e3")
			e.DataBlob = digestOf(other)
			return w.PutEvent(ctx, e, payload)
		},
		"and the event says": func() error {
			e := named("e3")
			e.DataBytes++
			return w.PutEvent(ctx, e, payload)
		},
		"brings no payload": func() error { return w.PutEvent(ctx, named("e3"), nil) },
		"names no content": func() error {
			return w.PutEvent(ctx, spec.SpoolEvent{ID: "e3", TS: at0(t), Project: "acme", Kind: "stop", Src: "hook"}, other)
		},
	} {
		if err := put(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want a refusal saying %q", err, want)
		}
	}

	if _, err := w.s.db.ExecContext(ctx, "DROP TABLE events"); err != nil {
		t.Fatal(err)
	}
	e := named("e4")
	e.DataBlob, e.DataBytes = digestOf(other), len(other)
	if err := w.PutEvent(ctx, e, other); err == nil {
		t.Fatal("an event with no events table to hold it was put")
	}
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FROM content`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("content holds %d rows (%v) after a failed event, want the 1 from before", rows, err)
	}
}

// The machine's events are rows with no project, written once however often
// they are put, and a request holding a fleet's event writes none of its.
//
// What it costs when this fails: the record of the outside calls is lost or
// doubled, or a fleet's events turn up in the machine's database.
func TestTheMachinesEventsAreRowsOfNoFleet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	one := spec.SpoolEvent{ID: "m1", TS: at0(t), Kind: "skein.edge", Src: "edges", Machine: "box", Data: map[string]any{"op": "up"}}
	two := one
	two.ID = "m2"
	for range 2 {
		if err := w.PutMachineEvents(ctx, []spec.SpoolEvent{one, two}); err != nil {
			t.Fatal(err)
		}
	}
	fleets, third := one, one
	fleets.ID, fleets.Project = "m3", "acme"
	third.ID = "m4"
	if err := w.PutMachineEvents(ctx, []spec.SpoolEvent{third, fleets}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a fleet's event among the machine's: %v, want ErrRefusedRow", err)
	}
	var n, fleetless int
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE project IS NULL) FROM events`).Scan(&n, &fleetless); err != nil || n != 2 || fleetless != 2 {
		t.Errorf("events holds %d rows, %d with no project (%v), want the 2 put", n, fleetless, err)
	}
}

// The machine's events are summed by the kind asked, one kind, a family of
// kinds by a prefix that ends in a dot, or every kind for "", in the
// window: a count and the latest time for each kind and the adapter, op,
// outcome and reason its data names, latest first, the time to the
// microsecond the database keeps.
//
// What it costs when this fails: doctor reads no outside call the machine's
// database holds, counts another kind's events as calls, or asks for spans
// that take in a call its spool lines hold, counting it twice.
func TestTheMachinesEventsAreSummedByTheKindAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := at0(t)
	call := func(id, op, outcome string, ts time.Time) spec.SpoolEvent {
		data := map[string]any{"adapter": "git", "op": op, "outcome": outcome}
		if outcome != "ok" {
			data["reason"] = "timeout"
		}
		return spec.SpoolEvent{ID: id, TS: ts, Kind: spec.Kind("git", op), Src: "edges", Machine: "box", Data: data}
	}
	if err := w.PutMachineEvents(ctx, []spec.SpoolEvent{
		call("m1", "fetch", "ok", at), call("m2", "fetch", "ok", at.Add(time.Minute+1500*time.Nanosecond)),
		call("m3", "fetch", "failed", at.Add(2*time.Minute)), call("m4", "fetch", "ok", at.Add(-2*time.Hour)),
		{ID: "m5", TS: at, Kind: "cli.run.start", Src: "cli", Machine: "box"},
		{ID: "m6", TS: at.Add(-time.Minute), Kind: "skein.edge.git.push", Src: "edges", Machine: "box"},
	}); err != nil {
		t.Fatal(err)
	}
	fetches := []string{
		"skein.edge.git.fetch git fetch failed timeout 1 " + at.Add(2*time.Minute).Format(time.RFC3339Nano),
		"skein.edge.git.fetch git fetch ok  2 " + at.Add(time.Minute+time.Microsecond).Format(time.RFC3339Nano),
	}
	for _, c := range []struct {
		kind string
		want []string
	}{
		{"skein.edge.", append(fetches, "skein.edge.git.push     1 "+at.Add(-time.Minute).Format(time.RFC3339Nano))},
		{"skein.edge.*", append(fetches, "skein.edge.git.push     1 "+at.Add(-time.Minute).Format(time.RFC3339Nano))},
		{"cli.run.start", []string{"cli.run.start     1 " + at.Format(time.RFC3339Nano)}},
		{"cli.run", nil},
		{"", append(fetches, "cli.run.start     1 "+at.Format(time.RFC3339Nano), "skein.edge.git.push     1 "+at.Add(-time.Minute).Format(time.RFC3339Nano))},
	} {
		got, err := w.MachineEventSums(ctx, c.kind, at.Add(-time.Hour), at.Add(time.Hour))
		var sums []string
		for _, s := range got {
			sums = append(sums, strings.Join([]string{s.Kind, s.Adapter, s.Op, string(s.Outcome), s.Reason, strconv.Itoa(s.Count), s.Latest.Format(time.RFC3339Nano)}, " "))
		}
		if err != nil || !slices.Equal(sums, c.want) {
			t.Errorf("MachineEventSums(%q) = %v\n%q; want\n%q", c.kind, err, sums, c.want)
		}
	}
}

// An event put later is the same row as one put now, found by its id: put
// both ways, it is still one row.
//
// What it costs when this fails: a take-in of kept events, which no answer
// waits on, counts an event twice when a hook sent it too.
func TestAnEventPutLaterIsTheSameRowAsOnePutNow(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	e := spec.SpoolEvent{ID: "e1", TS: at0(t), Project: "acme", Kind: "stop", Src: "hook"}
	if err := w.PutEventLater(ctx, e, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.PutEvent(ctx, e, nil); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE id = 'e1'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("events holds %d rows of e1 (%v), want 1", n, err)
	}
}

// A sum event, the calls a process counted in one row, is summed as the
// calls it holds: its data's count, 1 where it names none, so a reader that
// saw N rows sees N calls.
//
// What it costs when this fails: doctor counts a thousand calls as one.
func TestASumEventCountsTheCallsItHolds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := at0(t)
	data := func(n any) map[string]any {
		d := map[string]any{"adapter": "engineclient", "op": "instance-read", "outcome": "ok"}
		if n != nil {
			d["count"] = n
		}
		return d
	}
	kind := spec.Kind("engineclient", "instance-read")
	if err := w.PutMachineEvents(ctx, []spec.SpoolEvent{
		{ID: "s1", TS: at, Kind: kind, Src: "edges", Machine: "box", Data: data(int64(1000))},
		{ID: "s2", TS: at.Add(time.Second), Kind: kind, Src: "edges", Machine: "box", Data: data(nil)},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := w.MachineEventSums(ctx, spec.EdgeKindPrefix, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(got) != 1 || got[0].Count != 1001 {
		t.Errorf("MachineEventSums = %+v, %v; want the 1000 calls of the sum row and the one of the row without a count", got, err)
	}
}
