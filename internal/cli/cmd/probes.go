package cmd

import (
	"fmt"
	"strings"
)

// probeNotes are what plan says of the machine's [[probe]]s the Engine runs
// for this fleet: each command whole, how often and whom a failure tells.
// A machine.toml that can't be read is check's and doctor's to say.
func (fl *crew) probeNotes() []string {
	c, err := thisMachineConfig(fl.Dirs)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range c.Probes {
		if _, named := fl.Roster.Agent(p.Agent); named {
			out = append(out, fmt.Sprintf("probe %s: the Engine runs %s every %s, and tells %s when it fails",
				p.Name, strings.Join(p.Command, " "), p.Every, p.Agent))
		}
	}
	return out
}
