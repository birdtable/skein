package root

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/runrecord"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/clirun"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A run that changes something is recorded: argv with its secrets taken out,
// each change as printed, the code and the closing word the run ended on. A
// run that changes nothing, a dry run's changes and the hook record nothing;
// a run that stopped on a failure before an ending keeps that failure; and
// changes past runrecord.Kept are counted.
//
// What it costs when this fails: the record reads back runs that changed
// nothing, misses the ones that did, or keeps a token typed on a command
// line.
func TestTheRunLogKeepsTheRunsThatChangeSomething(t *testing.T) {
	isolate.Folders(t)
	dry, ended, died := cmd.Console().DryRun(), ui.Ended.Load(), ui.Died.Load()
	t.Cleanup(func() {
		cmd.Console().SetDryRun(dry)
		ui.Ended.Store(ended)
		ui.Died.Store(died)
		onChange = nil
	})
	run := func(argv []string, dryRun bool, body func()) []spec.SpoolEvent {
		t.Helper()
		kept.rows = nil
		cmd.Console().SetDryRun(dryRun)
		ui.Ended.Store(nil)
		ui.Died.Store(nil)
		j := openJournal(argv)
		body()
		j.finish(0)
		return kept.rows
	}

	read := run([]string{"skein", "agent"}, false, func() { ui.End(ui.Done("read")) })
	tried := run([]string{"skein", "agent", "stop", "builder-2"}, true, func() { cmd.Console().Change("close %s", "builder-2") })
	if openJournal([]string{"skein", "hook", "claude", "Stop"}) != nil {
		t.Error("the hook keeps a run record")
	}
	if len(read)+len(tried) != 0 {
		t.Fatalf("runs that changed nothing were kept: %+v %+v", read, tried)
	}

	const token = "ghp_" + "abcdefghijklmnopqrstuvwxyz0123456789"
	rows := run([]string{"skein", "agent", "stop", "builder-2", "--note=" + token}, false, func() {
		cmd.Console().Change("close %s  stood down clean", "builder-2")
		ui.End(ui.Done("builder-2 stood down"))
	})
	if len(rows) != 3 || rows[0].Kind != clirun.Started || rows[1].Kind != clirun.Changed || rows[2].Kind != clirun.Ended {
		t.Fatalf("the record: %+v", rows)
	}
	b, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(b), token) {
		t.Errorf("a secret reached the record: %v", err)
	}
	if line := rows[1].Str("line"); !strings.HasPrefix(line, "close builder-2") {
		t.Errorf("the change was kept as %q", line)
	}
	if end := rows[2]; end.Data["exit"] != 0 || end.Str("word") != ui.Done("").Word() || end.Str("what") != "builder-2 stood down" {
		t.Errorf("the end: %v", end.Data)
	}

	rows = run([]string{"skein", "fleet", "start"}, false, func() {
		for i := range runrecord.Kept + 5 {
			cmd.Console().Change("start %s", fmt.Sprint("builder-", i))
		}
		ui.Die("could not load %s", "builder-9")
	})
	end := rows[len(rows)-1]
	if len(rows) != runrecord.Kept+2 || end.Data["changes_not_kept"] != 5 {
		t.Errorf("%d rows, and %v changes counted past them", len(rows), end.Data["changes_not_kept"])
	}
	if end.Str("word") != ui.Failed("").Word() || end.Str("what") != "could not load builder-9" {
		t.Errorf("a run stopped on a failure ended as %v", end.Data)
	}
}
