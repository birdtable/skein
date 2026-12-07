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
//
// What it costs when this fails: the log can't be read just when the Engine
// is the thing that is broken.
func TestLog(t *testing.T) {
	t.Parallel()
	file := traces{log: []string{"from the file"}}
	other := errors.New("another contract")
	for name, c := range map[string]struct {
		logs   logs
		want   string
		unread error
	}{
		"up":     {logs{lines: []string{"from the Engine"}}, "from the Engine", nil},
		"down":   {logs{err: spec.ErrEngineDown}, "from the file", nil},
		"broken": {logs{err: other}, "from the file", other},
	} {
		lines, unread, err := Log(t.Context(), c.logs, file)
		if !slices.Equal(lines, []string{c.want}) || !errors.Is(unread, c.unread) || err != nil {
			t.Errorf("%s: %q, %v, %v", name, lines, unread, err)
		}
	}
}
