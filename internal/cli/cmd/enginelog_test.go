package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type engineSays struct{ err error }

func (s engineSays) Log(context.Context) (spec.EngineLog, error) {
	return spec.EngineLog{Lines: []string{"from the Engine"}}, s.err
}

// engine log prints the Engine's answer, the file's lines where it is down,
// and says why beside the file's where it can't be asked.
//
// What it costs when this fails: a person reads a log and does not know it
// is not the running Engine's.
func TestEngineLog(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLogs and EngineTraces
	swap(t, &EngineTraces, func(string) spec.EngineTraces { return engineLeft{} })
	d := paths.Dirs{State: isolate.TempDir(t)}
	for _, c := range []struct {
		err   error
		want  string
		noted bool
	}{
		{nil, "from the Engine", false},
		{spec.ErrEngineDown, "skein-engine: stopped", false},
		{errors.New("another contract"), "skein-engine: stopped", true},
	} {
		swap(t, &EngineLogs, func(string) spec.EngineLogs { return engineSays{c.err} })
		said, code := capture(t, func() int { return engineLog(t.Context(), d, "") })
		if code != 0 || !strings.Contains(said, c.want) || strings.Contains(said, "not read: the Engine") != c.noted {
			t.Errorf("%v: exit %d:\n%s", c.err, code, said)
		}
	}
	if said, _ := capture(t, func() int { return engineLog(t.Context(), d, "") }); strings.Contains(said, "printed outside its log") {
		t.Errorf("an empty panic file was named:\n%s", said)
	}
	// #4699: a panic file that holds anything is named, beside the lines.
	swap(t, &EngineTraces, func(string) spec.EngineTraces { return engineLeft{panics: "/state/engine/engine-panic.log"} })
	if said, code := capture(t, func() int { return engineLog(t.Context(), d, "") }); code != 0 || !strings.Contains(said, "printed outside its log, as a crash's trace, in /state/engine/engine-panic.log") {
		t.Errorf("the panic file was not named: exit %d:\n%s", code, said)
	}
	said, code := capture(t, func() int { return engineLog(t.Context(), d, "builder-2") })
	if code == 0 || strings.Contains(said, "skein-engine: stopped") {
		t.Errorf("an agent read it: exit %d:\n%s", code, said)
	}
}
