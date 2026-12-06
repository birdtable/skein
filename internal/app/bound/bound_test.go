package bound_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Every field of the binding comes back through bound as it went in: the
// run, the step and whether a turn is under way, which the hook stamps,
// with the rest. bound is the one way a surface reads the file (#1103).
//
// What it costs when this fails: a field the hook writes reads back empty,
// and a stop or the view says the agent has no run, or is idle mid turn.
func TestBoundReadsBackEveryFieldItWrote(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	pid := 4101
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	want := bound.Binding{Schema: bound.Schema, Project: "acme", Agent: "hub", SessionID: "s-1", Transcript: "/w/s-1.jsonl", Cwd: "/w/acme/hub",
		PID: &pid, PIDStart: "Wed Oct 21 09:00:00 2026", Source: "startup", Config: "c0ffee", Home: "work", Account: "work",
		AccountBy: bound.AccountByCommand, RunID: "01JDQ8Z4XKV3MW0000000000AA", At: at}
	full := reflect.ValueOf(&want).Elem()
	for i := range full.NumField() {
		if f := full.Field(i); f.IsZero() {
			switch f.Kind() {
			case reflect.String:
				f.SetString("x-" + full.Type().Field(i).Name)
			case reflect.Bool:
				f.SetBool(true)
			case reflect.Int, reflect.Int64:
				f.SetInt(3)
			default:
				t.Fatalf("give %s a value in the test", full.Type().Field(i).Name)
			}
		}
	}
	if err := bound.Write(d, want); err != nil {
		t.Fatal(err)
	}
	got, err := bound.Read(d, "acme", "hub")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("bound read back\n%+v, %v\nwant %+v", got, err, want)
	}
	if _, err := bound.Read(d, "acme", "nobody"); err != bound.ErrNone { //nolint:errorlint // the sentinel itself, as callers test it
		t.Errorf("no binding: %v", err)
	}
}
