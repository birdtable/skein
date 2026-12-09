package cmd

import (
	"errors"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/accounts"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// machineHomes is every config home on the machine (accounts.OnMachine),
// as the list reads them, and the ones that could not be read.
func machineHomes(d paths.Dirs) (accounts.Found, []spec.Home, []string, error) {
	def, err := spec.Wired.Runtime("").Homes.EnvHome(d.Home)
	if err != nil {
		return accounts.Found{}, nil, nil, err
	}
	cswap, err := accounts.Dir()
	if err != nil {
		return accounts.Found{}, nil, nil, err
	}
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return accounts.Found{}, nil, nil, err
	}
	cfg, cfgErr := readMachineConfig(mf)
	found := accounts.OnMachine(d, cswap, extraHomes(cfg), def)
	homes, unread := spec.Wired.Runtime("").Homes.HomesOf(found.Homes)
	if cfgErr != nil {
		unread = append(unread, "machine.toml: "+accounts.Pathless(cfgErr))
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
func extraHomes(c machine.Config) []accounts.Extra {
	var extra []accounts.Extra
	for _, h := range c.Accounts.Homes {
		extra = append(extra, accounts.Extra{Label: h.Label, Dir: h.Dir, Account: h.Account})
	}
	return extra
}

// accountOf is the label of the account the home labelled home runs on now,
// "" where it is not known, and note with its reset (observe.LimitedNote).
func accountOf(f accounts.Found, home, note string, now time.Time) (label, noted string) {
	if f.ReportErr != nil {
		return "", observe.LimitedNote(note, false, nil, now)
	}
	for _, h := range f.Homes {
		if h.Label == home {
			if a, ok := f.Report.AccountOf(h); ok {
				return a.Label(), observe.LimitedNote(note, a.ReadAt != nil, a.UsageWindows(), now)
			}
		}
	}
	return "", observe.LimitedNote(note, false, nil, now)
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

// channel is statusread.Channel on this machine's machine.toml, "" where it can't be read.
func (sr statusRead) channel(agents int, none bool) func(handed bool) string {
	c, err := thisMachineConfig(sr.dirs)
	return func(handed bool) string {
		return statusread.Channel(handed && err == nil, agents, spec.Channel.Warning(c.NotifyURL()), none)
	}
}
