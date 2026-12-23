package engineclient_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder an engine never wrote in reads as never up with no log; one it
// did gives its last time and the log's last whole lines, however long the
// log is.
//
// What it costs when this fails: status can't say when the engine was last
// up or why it ended.
func TestTraces(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	tr := engineclient.TracesAt(state)
	lines, lerr := tr.LogTail(2)
	if len(lines) != 0 || lerr != nil {
		t.Errorf("never up: %q %v", lines, lerr)
	}
	dir := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		spec.EngineLogFile: strings.Repeat("an old line\n", 10000) + "listening\n\nstopped\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lines, err := tr.LogTail(2)
	if !slices.Equal(lines, []string{"listening", "stopped"}) || err != nil {
		t.Errorf("tail %q %v", lines, err)
	}
}

// The Engine's log is day files, today's engine.log and the days
// before it named for the time each was set aside. The tail reads back
// across them, newest last, until it has its n lines; the panic file is
// none of them, and is named by Panics only where it holds anything. A
// tail of today's file alone gives one line here.
//
// What it costs when this fails: skein engine logs just after midnight
// shows nothing of the night before, or hides a crash's trace.
func TestTheLogTailReadsBackAcrossItsDays(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	dir := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tr := engineclient.TracesAt(state)
	for name, body := range map[string]string{
		"engine-2026-12-06T00-00-00.000-time.log": "the 5th\n",
		"engine-2026-12-07T00-00-00.000-time.log": "the 6th, early\nthe 6th, late\n",
		"engine-2026-12-08T00-00-00.000-time.log": "the 7th\n",
		spec.EngineLogFile:                        "today\n",
		spec.EnginePanicFile:                      "",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if lines, err := tr.LogTail(4); !slices.Equal(lines, []string{"the 6th, early", "the 6th, late", "the 7th", "today"}) || err != nil {
		t.Errorf("tail across the days: %q %v", lines, err)
	}
	if lines, err := tr.LogTail(50); len(lines) != 5 || lines[0] != "the 5th" || err != nil {
		t.Errorf("every day: %q %v", lines, err)
	}
	if p, err := tr.Panics(); p != "" || err != nil {
		t.Errorf("an empty panic file: %q %v, want none", p, err)
	}
	panics := filepath.Join(dir, spec.EnginePanicFile)
	if err := os.WriteFile(panics, []byte("panic: a test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := tr.Panics(); p != panics || err != nil {
		t.Errorf("a panic file that holds a trace: %q %v, want %s", p, err, panics)
	}
	if lines, err := tr.LogTail(50); slices.Contains(lines, "panic: a test") || err != nil {
		t.Errorf("the panic file read as a day of the log: %q %v", lines, err)
	}
}

// What the Engine writes as it stops is what a client reads with it down;
// a folder it never wrote in has no last stop, and a torn file is an error.
//
// What it costs when this fails: a person can't tell an Engine that stopped
// by itself from one that fell.
func TestLastStopIsWhatTheEngineLeft(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	tr := engineclient.TracesAt(state)
	if s, ran, err := tr.LastStop(); ran || err != nil {
		t.Errorf("never ran: %+v %v %v", s, ran, err)
	}
	want := spec.EngineStop{At: time.Date(2026, 12, 22, 14, 37, 0, 0, time.UTC), Reason: spec.EngineStopRested, After: "5m0s"}
	for _, s := range []spec.EngineStop{{At: want.At}, {At: want.At, Ending: []string{"acme", "tidy"}, Within: 30 * time.Second}, want} {
		if err := door.RecordStop(state, s); err != nil {
			t.Fatal(err)
		}
		if got, ran, err := tr.LastStop(); !reflect.DeepEqual(got, s) || !ran || err != nil {
			t.Errorf("%+v %v %v, want %+v", got, ran, err, s)
		}
	}
	if err := os.WriteFile(filepath.Join(state, spec.EngineSocketFolder, spec.EngineStopFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ran, err := tr.LastStop(); ran || err == nil {
		t.Errorf("a torn file: %v %v", ran, err)
	}
}
