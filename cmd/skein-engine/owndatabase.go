package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// endsOfOthers is how many skein-databases of another release one ask ends:
// one that is there again each time is started by something else.
const endsOfOthers = 3

// An ownDatabase has the skein-database of this Engine's release answer. An
// upgrade into another folder, or going back, leaves the one before running,
// and that one takes no write from this Engine: it is ended, and the one
// beside this Engine started. A supervisor runs one Up at a time.
type ownDatabase struct {
	program string // the skein-database beside this Engine
	build   string // what one of this Engine's build says it is
	// up has one answer, whichever it is, starting program where none runs, and
	// stop ends the one that runs, once shown to be the process its lock names.
	up   func(context.Context) (spec.DatabaseHealth, error)
	stop func(context.Context) error
	say  func(format string, args ...any)

	// settled is that this Engine started program, or had one from there
	// answer. The build is then no longer asked: it is what program holds, and
	// an Engine whose own file is replaced ends by itself.
	settled bool
}

// Up answers once this Engine's own skein-database does, or why it can't be
// had, naming the process a person has to end where it could not be ended.
func (o *ownDatabase) Up(ctx context.Context) error {
	for ends := 0; ; ends++ {
		h, err := o.up(ctx)
		if err != nil {
			return err
		}
		own, err := o.runs(h)
		if err != nil {
			return err
		}
		if own {
			o.settled = true
			return nil
		}
		is := fmt.Sprintf("%s, process %d of %s", h.Build, h.PID, orUnread(h.Program))
		if ends == endsOfOthers {
			return fmt.Errorf("%s runs in place of this Engine's own, %s, and is there again after %d were ended: something starts it", is, o.program, ends)
		}
		o.say("%s is of another release than this Engine: it is ended, and %s started", is, o.program)
		if err := o.stop(ctx); err != nil {
			return fmt.Errorf("%s is of another release than this Engine, takes no write from it and could not be ended: %w; end process %d, and this Engine starts its own", is, err, h.PID)
		}
	}
}

// runs is whether the one that said h is this Engine's own. An install that
// lacks one ends none: it has nothing to start in its place.
func (o *ownDatabase) runs(h spec.DatabaseHealth) (bool, error) {
	own, err := os.Stat(o.program)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, fmt.Errorf("%s is missing, where a release carries it beside skein-engine; %s, process %d of %s, is of another release and is left running", o.program, h.Build, h.PID, orUnread(h.Program))
	case err != nil:
		return false, fmt.Errorf("whether process %d is this Engine's own skein-database can't be read: %w", h.PID, err)
	}
	runs, err := os.Stat(h.Program)
	if err != nil { // gone, as an upgrade takes the release before away
		return false, nil //nolint:nilerr // this Engine's own is there
	}
	return os.SameFile(own, runs) && (o.settled || h.Build == o.build), nil
}

func orUnread(program string) string {
	if program == "" {
		return "a program it does not name"
	}
	return program
}
