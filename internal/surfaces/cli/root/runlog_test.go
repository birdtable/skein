package root

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-run/runlog"

	"github.com/birdtable/skein/internal/app/runrecord"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/clirun"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// The run log keeps one record for each run that changes something: argv with its secrets taken out, each change as printed, the code
// and the closing word the run ended on. A run that changes nothing, a dry
// run's changes and the hook leave nothing; a run that stopped on a failure
// before an ending keeps that failure; changes past runrecord.Kept are counted;
// a full log is moved aside; and the log is never the ledger's runs.jsonl.
//
// What it costs when this fails: the run log reads back runs that changed
// nothing, misses the ones that did, keeps a token typed on a command line,
// or writes its records into the ledger and breaks every reader of it.
func TestTheRunLogKeepsTheRunsThatChangeSomething(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dry, ended, died := cmd.Console().DryRun(), ui.Ended, ui.Died
	t.Cleanup(func() { cmd.Console().SetDryRun(dry); ui.Ended, ui.Died, onChange = ended, died, nil })
	path := runLogPath(t)
	read := func() []runlog.Record {
		t.Helper()
		runs, err := runlog.Log{Path: path}.Read(context.Background())
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return runs
	}
	run := func(argv []string, dryRun bool, body func()) {
		t.Helper()
		cmd.Console().SetDryRun(dryRun)
		ui.Ended, ui.Died = nil, ""
		j := openJournal(argv)
		body()
		j.finish(0)
	}

	run([]string{"skein", "status"}, false, func() { ui.End(ui.Done("read")) })
	run([]string{"skein", "stop", "builder-2"}, true, func() { cmd.Console().Change("close %s", "builder-2") })
	if openJournal([]string{"skein", "hook", "claude", "Stop"}) != nil {
		t.Error("the hook keeps a run log")
	}
	if runs := read(); len(runs) != 0 {
		t.Fatalf("runs that changed nothing were kept: %+v", runs)
	}

	const token = "ghp_" + "abcdefghijklmnopqrstuvwxyz0123456789"
	run([]string{"skein", "stop", "builder-2", "--apply", "--note=" + token}, false, func() {
		cmd.Console().Change("close %s  stood down clean", "builder-2")
		ui.End(ui.Done("builder-2 stood down"))
	})
	runs := read()
	if len(runs) != 1 {
		t.Fatalf("%d runs, want 1: %+v", len(runs), runs)
	}
	r := runs[0]
	if strings.Contains(strings.Join(r.Argv, " "), token) || r.Argv[1] != "stop" {
		t.Errorf("argv kept as %q", r.Argv)
	}
	if r.Interrupted() || r.Code != 0 || r.Outcome != ui.Done("").Word() || r.Summary != "builder-2 stood down" ||
		len(r.Changes) != 1 || !strings.HasPrefix(r.Changes[0], "close builder-2") {
		t.Errorf("the record: %+v", r)
	}

	run([]string{"skein", "up", "--apply"}, false, func() {
		for i := range runrecord.Kept + 5 {
			cmd.Console().Change("start %s", fmt.Sprint("builder-", i))
		}
		ui.Die("could not load %s", "builder-9")
	})
	r = read()[1]
	var over int
	if ok, err := r.Field("changes_not_kept", &over); !ok || err != nil || over != 5 || len(r.Changes) != runrecord.Kept {
		t.Errorf("kept %d changes and counted %d past them (%v %v)", len(r.Changes), over, ok, err)
	}
	if r.Outcome != ui.Failed("").Word() || r.Summary != "could not load builder-9" {
		t.Errorf("a run stopped on a failure ended as %q %q", r.Outcome, r.Summary)
	}

	limit := clirun.Limit
	t.Cleanup(func() { clirun.Limit = limit })
	clirun.Limit = 1
	run([]string{"skein", "park", "builder-2", "--apply"}, false, func() { cmd.Console().Change("park %s", "builder-2") })
	if runs := read(); len(runs) != 1 || runs[0].Argv[1] != "park" {
		t.Errorf("a full log was not moved aside: %d runs", len(runs))
	}
	old, err := runlog.Log{Path: path + ".1"}.Read(context.Background())
	if err != nil || len(old) != 2 {
		t.Errorf("the log moved aside holds %d runs: %v", len(old), err)
	}
	if b, err := json.Marshal(old); err != nil || strings.Contains(string(b), token) {
		t.Errorf("a secret reached the log moved aside: %v", err)
	}
}

// runLogPath is the run log's file under the test's state folder, held apart from the
// ledger's.
func runLogPath(t *testing.T) string {
	t.Helper()
	d, err := cmd.ReadDirs()
	if err != nil {
		t.Fatal(err)
	}
	path, err := clirun.Path(d)
	if err != nil {
		t.Fatal(err)
	}
	if l, err := ledger.Path(d); err != nil || l == path {
		t.Fatalf("the run log is the ledger's file: %s %v", path, err)
	}
	return path
}
