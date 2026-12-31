package databaseclient

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Has is whether d's state folder holds fleet's database. It opens nothing.
func Has(d paths.Dirs, fleet string) (bool, error) {
	path, err := d.FleetDatabase(fleet)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("whether there is a database at %s can't be read: %w", path, err)
	}
	return true, nil
}

// Step has s's program open each of names, which steps it to the program's own
// layout, while no Engine has them open. One that runs already is ended first
// with end, since it may be an older release's, and the program is ended after,
// so the next to open the files can. A step that was not made ends it, with
// spec.ErrNotStepped; broken are the databases that did not open for
// another reason. With back, a release before this one, each is then set back
// to that release's layout, every row kept, and one that is not ends it.
func (s Starter) Step(ctx context.Context, names []string, back string, end func(pid int, start string) error) (broken []spec.BrokenDatabase, err error) {
	if _, err := Stop(ctx, s.State, end); err != nil {
		return nil, err
	}
	p, err := s.Up(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		p.Close()
		// The caller may have gone away, and the program holds the files.
		if _, e := Stop(context.WithoutCancel(ctx), s.State, end); e != nil {
			err = errors.Join(err, fmt.Errorf("it still has the databases open: %w", e))
		}
	}()
	for _, name := range names {
		switch err := p.openWhole(ctx, name); {
		case err == nil && back != "":
			if _, err := New(p.To(name), "").StepBack(ctx, back); err != nil {
				return broken, fmt.Errorf("%s was not set back: %w", name, err)
			}
		case err == nil:
		case errors.Is(err, spec.ErrNotStepped), errors.Is(err, ErrNoAnswer), ctx.Err() != nil:
			return broken, fmt.Errorf("%s: %w", name, err)
		default:
			broken = append(broken, spec.BrokenDatabase{Name: name, Reason: err.Error()})
		}
	}
	return broken, nil
}

// openWhole is Open for as long as the open takes: an asker that gives up ends
// no open, so it asks again while the program answers its health.
func (p *Program) openWhole(ctx context.Context, name string) error {
	for {
		err := p.Open(ctx, name)
		if !errors.Is(err, ErrNoAnswer) {
			return err
		}
		if _, up := p.Health(ctx); up != nil {
			return err
		}
	}
}
