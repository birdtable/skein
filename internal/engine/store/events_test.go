//go:build cgo

package store

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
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
		Native: "Stop", Data: map[string]any{"tool": "Bash"}, DataBlob: "abc", DataBytes: 9000,
	}
	again := full
	again.Kind = "other"
	bare := spec.SpoolEvent{ID: "e2", TS: at0(t), Project: "acme", Kind: "stop", Src: "hook"}
	for _, e := range []spec.SpoolEvent{full, again, bare} {
		if err := w.PutEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	const row = `SELECT concat_ws(' ', kind, machine, agent, start_id, instance_of, runtime, runtime_version,
		session_id, step_id, run_id, config_version_id, pid, pid_start, cwd, src, native, fields::VARCHAR,
		data_digest, data_bytes, project) FROM events WHERE id = ?`
	for id, want := range map[string]string{
		"e1": `stop box hub st1 builder claude 2.1 s1 p1 r1 c1 41 then /work hook Stop {"tool":"Bash"} abc 9000 acme`,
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
		if err := w.PutEvent(ctx, e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("put %+.80v: %v, want a refusal saying %q", e.ID, err, want)
		}
	}
	var n int
	if err := w.s.db.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&n); err != nil || n != 0 {
		t.Errorf("events holds %d rows (%v), want none", n, err)
	}
}
