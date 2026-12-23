package cmd

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// machineHomes is every config home on the machine (account.OnMachine),
// as the list reads them, and the ones that could not be read, for a command
// a person runs: in the process's own environment.
func machineHomes(d paths.Dirs) (account.Found, []spec.Home, []string, error) {
	return machineHomesIn(context.Background(), d) //nolint:forbidigo // a command a person runs, which has no context of its own
}

// machineHomesIn is machineHomes in the environment ctx carries, whose
// variables name the runtime's home and the switcher's folder.
func machineHomesIn(ctx context.Context, d paths.Dirs) (account.Found, []spec.Home, []string, error) {
	e, err := environ.From(ctx)
	if err != nil {
		return account.Found{}, nil, nil, err
	}
	def, err := spec.Wired.Runtime("").Homes.EnvHome(e, d.Home)
	if err != nil {
		return account.Found{}, nil, nil, err
	}
	cswap, err := account.Dir(e)
	if err != nil {
		return account.Found{}, nil, nil, err
	}
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return account.Found{}, nil, nil, err
	}
	cfg, cfgErr := readMachineConfig(mf)
	found := account.OnMachine(d, cswap, extraHomes(cfg), def)
	homes, unread := spec.Wired.Runtime("").Homes.HomesOf(found.Homes)
	if cfgErr != nil {
		unread = append(unread, "machine.toml: "+account.Pathless(cfgErr))
	}
	return found, homes, unread, nil
}

// switcherIn is the account switcher's folder in the environment ctx carries.
func switcherIn(ctx context.Context) (string, error) {
	e, err := environ.From(ctx)
	if err != nil {
		return "", err
	}
	return account.Dir(e)
}

// readMachineConfig is machine.toml at path; a machine with none has the zero
// config and no error.
func readMachineConfig(path string) (roster.Machine, error) {
	c, err := rostertree.ReadMachine(path)
	if errors.Is(err, machine.ErrNoConfig) {
		err = nil
	}
	return c, err
}

// thisMachineConfig is this machine's machine.toml (readMachineConfig).
func thisMachineConfig(d paths.Dirs) (roster.Machine, error) {
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return roster.Machine{}, err
	}
	return readMachineConfig(mf)
}

// extraHomes are the homes machine.toml's [accounts] names.
func extraHomes(c roster.Machine) []account.Extra {
	var extra []account.Extra
	for _, h := range c.Accounts.Homes {
		extra = append(extra, account.Extra{Label: h.Label, Dir: h.Dir, Account: h.Account})
	}
	return extra
}

// accountOf is the label of the account the home labelled home runs on now,
// "" where it is not known, and note with its reset and the reset itself
// (observe.LimitedNote).
func accountOf(f account.Found, home, note string, now time.Time) (string, string, time.Time) {
	label, read, windows := "", false, []spec.UsageWindow(nil)
	for _, h := range f.Homes {
		if a, ok := f.Report.AccountOf(h); ok && h.Label == home && f.ReportErr == nil {
			label, read, windows = a.Label(), a.ReadAt != nil, a.UsageWindows()
		}
	}
	noted, until := observe.LimitedNote(note, read, windows, now)
	return label, noted, until
}

// allUnread is whether every home lost both its sources.
func allUnread(unread []string, homes []spec.Home) bool {
	for _, h := range homes {
		n := 0
		for _, u := range unread {
			if strings.HasPrefix(u, h.Label+": ") {
				n++
			}
		}
		if n < 2 {
			return false
		}
	}
	return true
}
