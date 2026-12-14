package cmd

import (
	"errors"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// machineHomes is every config home on the machine (account.OnMachine),
// as the list reads them, and the ones that could not be read.
func machineHomes(d paths.Dirs) (account.Found, []spec.Home, []string, error) {
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return account.Found{}, nil, nil, err
	}
	cfg, cfgErr := readMachineConfig(mf)
	return machineHomesWith(d, cfg, cfgErr)
}

// machineHomesWith is machineHomes over cfg, machine.toml as it was read,
// or cfgErr where it could not be: a fleet open hands in its tree's, and
// the file is not read again.
func machineHomesWith(d paths.Dirs, cfg machine.Config, cfgErr error) (account.Found, []spec.Home, []string, error) {
	def, err := spec.Wired.Runtime("").Homes.EnvHome(d.Home)
	if err != nil {
		return account.Found{}, nil, nil, err
	}
	cswap, err := account.Dir()
	if err != nil {
		return account.Found{}, nil, nil, err
	}
	found := account.OnMachine(d, cswap, extraHomes(cfg), def)
	homes, unread := spec.Wired.Runtime("").Homes.HomesOf(found.Homes)
	if cfgErr != nil {
		unread = append(unread, "machine.toml: "+account.Pathless(cfgErr))
	}
	return found, homes, unread, nil
}

// readMachineConfig is machine.toml at path; a machine with none has the zero
// config and no error.
func readMachineConfig(path string) (machine.Config, error) {
	c, err := machine.ReadConfig(path)
	if errors.Is(err, machine.ErrNoConfig) {
		err = nil
	}
	return c, err
}

// thisMachineConfig is this machine's machine.toml (readMachineConfig).
func thisMachineConfig(d paths.Dirs) (machine.Config, error) {
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return machine.Config{}, err
	}
	return readMachineConfig(mf)
}

// extraHomes are the homes machine.toml's [accounts] names.
func extraHomes(c machine.Config) []account.Extra {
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
