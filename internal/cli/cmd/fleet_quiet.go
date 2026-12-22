package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// openFleetQuiet is openFleet saying nothing: a failure is its words, as an
// error, for its caller to say or hand on, and the code it ends with. It
// writes to no stream of the process's: in the Engine's worker a Command
// opens the fleet beside the rounds, and a stream swapped for the open
// would take their lines too, or be left closed by an open beside it.
func openFleetQuiet(d paths.Dirs, file string) (*crew, int, error) {
	t, kind, err := treeOr(d, file, config.LoadKept)
	if err != nil {
		return nil, ending.Code(kind), err
	}
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, ending.Code(ending.Failed), fmt.Errorf("%s: %w", t.Formation.Path(), err)
	}
	found, homes, _, err := machineHomes(d)
	if err != nil {
		return nil, ending.Code(ending.Failed), fmt.Errorf("could not find Claude's config homes: %w", err)
	}
	cswap, err := account.Dir()
	if err != nil {
		return nil, ending.Code(ending.Failed), fmt.Errorf("could not tell where the account switcher keeps its files: %w", err)
	}
	gitread.SetStatusTimeout(machineOf(t.Machine).Git.Timeout())
	gitread.SetFetchTimeout(machineOf(t.Machine).Git.FetchTimeoutDur())
	return asked(withHost(&crew{Dirs: d, Tree: t, Roster: t.Formation, Launcher: l, Homes: homes, Switcher: cswap, Now: fleetNow, GitWrite: GitWrite, found: found})), 0, nil
}

// commandFleet is the fleet at file as a worker's Command opens it, for
// action: a failure is said in the worker's log and told to the Command's
// caller, its words with it, so the caller's refusal names its reason.
func commandFleet(ctx context.Context, action, file string) (*crew, int) {
	d, err := foldersOr()
	if err != nil {
		return nil, refusedBecause(ctx, action, ending.Failed, fmt.Errorf("could not read skein's folders: %w", err))
	}
	fl, code, err := openFleetQuiet(d, file) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		return nil, refusedBecause(ctx, action, ending.KindOf(code), fmt.Errorf("could not open the fleet: %w", err))
	}
	return askedBy(ctx, fl), 0
}

// foldersOr is ReadFolders saying nothing: a failure is its error.
func foldersOr() (paths.Dirs, error) {
	if ReadDirs == nil {
		return paths.Dirs{}, errors.New("nothing reads them in this build")
	}
	return ReadDirs()
}

// refusedBecause says err, why action was refused, in the worker's log and
// to the Command's caller, and is the code of kind.
func refusedBecause(ctx context.Context, action, kind string, err error) int {
	ui.Warn("%s: %v", action, err)
	tell(ctx, spec.EngineActionRefused, action, err.Error())
	return ending.Code(kind)
}
