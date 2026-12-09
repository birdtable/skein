package engine

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// logs is an Engine's answer to the read of its log.
type logs struct {
	lines []string
	err   error
}

func (l logs) Log(context.Context) (spec.EngineLog, error) {
	return spec.EngineLog{Lines: l.lines}, l.err
}

// An Engine that answers is what is read; one that is down leaves its file,
// with nothing to say; one that can't be asked leaves its file and says why.
// A panic file that holds anything is named after the lines, whichever
// read them, and one that can't be read says so (#4699).
//
// What it costs when this fails: the log can't be read just when the Engine
// is the thing that is broken, or a crash's trace sits where nobody looks.
func TestLog(t *testing.T) {
	t.Parallel()
	file := traces{log: []string{"from the file"}}
	crashed := traces{log: []string{"from the file"}, panics: "/state/engine/engine-panic.log"}
	unreadable := traces{log: []string{"from the file"}, panicErr: errors.New("permission denied")}
	other := errors.New("another contract")
	for name, c := range map[string]struct {
		logs   logs
		traces traces
		want   string
		notes  []string
	}{
		"up":     {logs{lines: []string{"from the Engine"}}, file, "from the Engine", nil},
		"down":   {logs{err: spec.ErrEngineDown}, file, "from the file", nil},
		"broken": {logs{err: other}, file, "from the file", []string{"not read: the Engine: another contract; this is its log's file"}},
		"up, crashed before": {logs{lines: []string{"from the Engine"}}, crashed, "from the Engine",
			[]string{"the Engine printed outside its log, as a crash's trace, in /state/engine/engine-panic.log"}},
		"down, its panic file unread": {logs{err: spec.ErrEngineDown}, unreadable, "from the file",
			[]string{"not read: the Engine's panic file: permission denied"}},
	} {
		tail, err := Log(t.Context(), c.logs, c.traces)
		if !slices.Equal(tail.Lines, []string{c.want}) || !slices.Equal(tail.Notes, c.notes) || err != nil {
			t.Errorf("%s: %q, notes %q, %v", name, tail.Lines, tail.Notes, err)
		}
	}
}
