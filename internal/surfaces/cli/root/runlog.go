package root

// The run log: each run that changes something keeps one
// record, through app/runrecord, never in the ledger's runs.jsonl. The root
// says which run keeps one and how it ended: it is told every real change
// through the session's OnChange (root.go), which a dry run never calls, so a run that changes
// nothing leaves nothing; and the hook keeps none, its volume being the
// spool's.

import (
	"strings"

	"github.com/birdtable/skein/internal/app/runrecord"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A journal is one run's record and the hook into ui that feeds it.
type journal struct{ rec *runrecord.Journal }

// readOnce reads skein's folders once for the run and has every later
// cmd.ReadDirs of it answer that read, so the journal and the command it
// records take one read of the environment (#3455). What it gives back puts
// cmd.ReadDirs back as it was.
func readOnce() (restore func()) {
	read := cmd.ReadDirs
	if read == nil {
		return func() {}
	}
	d, err := read()
	cmd.ReadDirs = func() (paths.Dirs, error) { return d, err }
	return func() { cmd.ReadDirs = read }
}

// openJournal is the record of the run argv makes, told every change it
// makes; nil for the hook's, or where the state folder is not known. It
// reads skein's folders through cmd.ReadDirs, as the command beside it does.
// onChange is told each change the run makes, by the session (root.go): the
// run log's, while one is open.
var onChange func(line string) //nolint:gochecknoglobals // the run log of this one run

func openJournal(argv []string) *journal {
	if len(argv) == 0 || hookRun(argv[1:]) || cmd.ReadDirs == nil {
		return nil
	}
	d, err := cmd.ReadDirs()
	if err != nil {
		return nil
	}
	to, err := spec.WiredRunRecords(d.State)
	if err != nil {
		return nil
	}
	rec := runrecord.Open(to, argv)
	onChange = rec.Change
	return &journal{rec: rec}
}

// finish closes the record with code and the ending the run printed, or the
// failure it stopped on. A record that could not be written is said once,
// on stderr, and never changes the run's code.
func (j *journal) finish(code int) {
	if j == nil {
		return
	}
	onChange = nil
	word, what := closing()
	if err := j.rec.Finish(code, word, what); err != nil {
		ui.Warn("the run log %s was not written whole: %v", j.rec.Where(), err)
	}
}

// closing is the closing word and sentence the run printed, the failure it
// stopped on where it printed none, or nothing.
func closing() (word, what string) {
	switch {
	case ui.Ended != nil:
		return ui.Ended.Word(), ui.Ended.What()
	case ui.Died != "":
		e := ui.Failed(ui.Died)
		return e.Word(), e.What()
	}
	return "", ""
}

// hookRun is whether args run the hook: its first word that is not a flag
// is the hook's name.
func hookRun(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a == names.Hook
		}
	}
	return false
}
