package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/warm"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// guards are R4's, in the order R4 lists them.
func (fl *crew) guards() *guard.Registry {
	f, m := fl.Roster, machineOf(fl.Tree.Machine)
	shares := map[string]float64{}
	for n, tm := range f.Teams {
		shares[n] = tm.Share
	}
	ph := lifecycle.PhaseGuard(f, fl.Dirs, fl.Now, lifecycle.PhaseFirst{Releases: &fl.Releases, Read: &fl.PhaseRead, Ahead: fl.phaseAhead}, phaseSource)
	return new(guard.Registry).MustAdd(guard.NameCap, guard.Cap{Max: f.Cap}).
		MustAdd(guard.NameShare, guard.Share{Cap: f.Cap, Shares: shares}).
		MustAdd(guard.NameKind, guard.KindMax{}).
		MustAdd(guard.NamePhase, ph).
		MustAdd(guard.NameMachine, guard.Machine{Sharing: m.Sharing(machine.Derive)}).
		MustAdd(guard.NameMemory, guard.Memory{Limits: m.Memory.Limits(), Read: func() spec.MemoryReading { return MachineInfo(fl.Dirs.State).Reading() }}).
		MustAdd(lifecycle.DiskGuard(m.DiskLimits(), func() spec.DiskReading { return MachineInfo(fl.Dirs.State).Disk })).
		MustAdd(guard.NameAccount, &guard.Account{Accounts: accountsAt(fl.Switcher, func() []spec.ConfigHome { return fl.found.Homes }),
			On: m.Guards.AccountGuard(), Reserve: m.Guards.AccountReserve, Scoped: m.Accounts.Scoped, Now: fl.Now}).
		MustAdd(guard.NameHolder, guard.Holder{}).MustAdd(lifecycle.SetupGuard(f, warm.Failed(fl.Dirs)))
}

// aheadPhase begins a releasing crew's fresh phase read (plan's and up's),
// so its fetch runs beside the fleet's read; the crew's first phase check
// takes its answer. A crew that has read the phase, or releases nothing,
// begins none.
func (fl *crew) aheadPhase(ctx context.Context) {
	if fl.Releases && !fl.PhaseRead && fl.phaseAhead == nil {
		fl.phaseAhead = lifecycle.AheadPhase(ctx, fl.Roster, fl.Dirs, fl.Now, phaseSource)
	}
}

// The plugin skein passes every session: its hooks and the
// standdown skill, under d's data folder, ${XDG_DATA_HOME:-~/.local/share}/skein.
func pluginDir(d paths.Dirs) (string, error) {
	if d.Data == "" {
		return "", errors.New("skein's data folder is not known, where the machine's plugin is")
	}
	return filepath.Join(d.Data, "plugins", "claude"), nil
}

// mcpDefs are the MCP servers a roster may name: Claude's .mcp.json shape
// in mcp.json beside machine.toml, then beside skein.toml, the project's
// winning a name both define.
func (fl *crew) mcpDefs() (map[string]json.RawMessage, error) {
	defs := map[string]json.RawMessage{}
	mp, err := machine.ConfigPath(fl.Dirs)
	if err != nil {
		return nil, err
	}
	for _, p := range []string{filepath.Join(filepath.Dir(mp), "mcp.json"), filepath.Join(fl.Tree.Dir(), "mcp.json")} {
		b, err := os.ReadFile(p) //nolint:gosec // the person's and the project's own files
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		d, err := spec.Wired.Runtime(fl.Roster.RuntimeOf("")).MCP.ParseMCPDefs(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		for k, v := range d {
			defs[k] = v
		}
	}
	return defs, nil
}
