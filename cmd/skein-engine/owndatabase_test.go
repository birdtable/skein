package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An Engine ends a skein-database that is not its own release's, once, and
// has its own answer: one of another build in its folder, one in another
// folder, one whose file is gone, one that does not say what it runs. Its own
// is left alone, whatever build it says once this Engine started it. One it
// can't end is named by its process, one that is there again each time is not
// ended for ever, and an install with no skein-database ends none.
//
// What it costs when this fails: after an upgrade the Engine's every write is
// refused until a person finds and ends the program, or the Engine ends its
// own skein-database again and again.
func TestTheEngineEndsAnotherReleasesDatabase(t *testing.T) {
	t.Parallel()
	const mine = "skein-database v2"
	folder := isolate.TempDir(t)
	put := func(name string) string {
		p := filepath.Join(folder, name)
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	own, other, gone := put("own"), put("other"), filepath.Join(folder, "gone")
	stuck := errors.New("it does not end")
	for name, c := range map[string]struct {
		program string // own where empty
		running spec.DatabaseHealth
		settled bool
		again   bool // another starts the running one each time
		stop    error
		ends    int
		says    string // the error's words, none where it is had
	}{
		"its own":                      {running: spec.DatabaseHealth{Build: mine, Program: own}},
		"another build in its folder":  {running: spec.DatabaseHealth{Build: "skein-database v1", Program: own}, ends: 1},
		"another folder":               {running: spec.DatabaseHealth{Build: mine, Program: other}, ends: 1},
		"a file that is gone":          {running: spec.DatabaseHealth{Build: mine, Program: gone}, ends: 1},
		"one that names no file":       {running: spec.DatabaseHealth{Build: mine}, ends: 1},
		"its own, of another build":    {running: spec.DatabaseHealth{Build: "a build", Program: own}, settled: true},
		"another folder, much later":   {running: spec.DatabaseHealth{Build: mine, Program: other}, settled: true, ends: 1},
		"one that does not end":        {running: spec.DatabaseHealth{Build: mine, Program: other}, stop: stuck, ends: 1, says: "end process 41"},
		"one that is there every time": {running: spec.DatabaseHealth{Build: mine, Program: other}, again: true, ends: endsOfOthers, says: "something starts it"},
		"an install with none":         {program: gone, running: spec.DatabaseHealth{Build: mine, Program: other}, says: "left running"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			running, ends, said := c.running, 0, []string{}
			running.PID = 41
			o := &ownDatabase{program: own, build: mine, settled: c.settled,
				up: func(context.Context) (spec.DatabaseHealth, error) { return running, nil },
				stop: func(context.Context) error {
					ends++
					if c.stop == nil && !c.again {
						running = spec.DatabaseHealth{Build: mine, Program: own, PID: 42}
					}
					return c.stop
				},
				say: func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) }}
			if c.program != "" {
				o.program = c.program
			}
			err := o.Up(t.Context())
			if (err != nil) != (c.says != "") || err != nil && !strings.Contains(err.Error(), c.says) {
				t.Errorf("it ended on %v, want %q", err, c.says)
			}
			if c.stop != nil && !errors.Is(err, c.stop) {
				t.Errorf("it ended on %v, which does not say why: %v", err, c.stop)
			}
			if ends != c.ends || len(said) != c.ends {
				t.Errorf("it ended %d and said %q, want %d", ends, said, c.ends)
			}
		})
	}
}
