package roster

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The size past which doctor warns of what an agent's scratch and tmp hold, where
// machine.toml's [guards] sets none.
const (
	DefaultScratchWarnBytes int64 = 2 << 30
	DefaultScratchWarnFiles int64 = 200_000
)

// ScratchWarn is the size past which doctor warns of what an agent's scratch and tmp
// hold: [guards] scratch_warn_bytes and scratch_warn_files, each its default where it is
// unset or below 1, which check warns of (badScratchLimits).
func (g MachineGuards) ScratchWarn() (bytes, files int64) {
	bytes, files = DefaultScratchWarnBytes, DefaultScratchWarnFiles
	if n := g.ScratchWarnBytes; n != nil && *n >= 1 {
		bytes = *n
	}
	if n := g.ScratchWarnFiles; n != nil && *n >= 1 {
		files = *n
	}
	return bytes, files
}

// badScratchLimits is each scratch limit of machine.toml's that is below 1: no limit, and
// a file that loaded before the check was made still loads.
func (t *Tree) badScratchLimits() []Warning {
	if t.machine == nil || t.Machine == nil {
		return nil
	}
	var out []Warning
	g := t.Machine.Guards
	for _, l := range []struct {
		key string
		set *int64
		def int64
	}{
		{"guards.scratch_warn_bytes", g.ScratchWarnBytes, DefaultScratchWarnBytes},
		{"guards.scratch_warn_files", g.ScratchWarnFiles, DefaultScratchWarnFiles},
	} {
		if l.set != nil && *l.set < 1 {
			out = append(out, Warning{File: t.machine.Show, Line: LineOf(t.machine.Lines, l.key),
				Msg: fmt.Sprintf("%s is %d, and a limit is 1 or more: it is read as %d", l.key, *l.set, l.def)})
		}
	}
	return out
}

// badLanes is each [lanes] entry that names an agent the roster lacks, names one twice, or
// joins fewer than two. The agents it does name are joined as before (InLane).
func (t *Tree) badLanes() []Warning {
	if t.project == nil {
		return nil
	}
	var out []Warning
	for _, lane := range sortedKeys(t.Formation.Lanes) {
		var wrong, joined []string
		for _, name := range t.Formation.Lanes[lane] {
			_, known := t.Formation.Agent(name)
			switch {
			case !known:
				why := fmt.Sprintf("%q is no agent on the roster", name)
				if near := nearest.Name(name, t.Agents()); near != "" {
					why += fmt.Sprintf(" (did you mean %q?)", near)
				}
				wrong = append(wrong, why)
			case slices.Contains(joined, name):
				wrong = append(wrong, fmt.Sprintf("%q is named twice", name))
			default:
				joined = append(joined, name)
			}
		}
		if len(joined) < 2 {
			wrong = append(wrong, "it joins nobody, as a lane needs two of the roster's agents")
		}
		if len(wrong) > 0 {
			at := "lanes." + lane
			out = append(out, Warning{File: t.project.Show, Line: LineOf(t.project.Lines, at), Msg: at + ": " + strings.Join(wrong, "; ")})
		}
	}
	return out
}
