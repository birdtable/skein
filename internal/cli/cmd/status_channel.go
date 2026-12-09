package cmd

import (
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// channel is statusread.Channel on this machine's machine.toml, "" where it can't be read.
func (sr statusRead) channel(agents int, none bool) func(handed bool) string {
	c, err := thisMachineConfig(sr.dirs)
	return func(handed bool) string {
		return statusread.Channel(handed && err == nil, agents, spec.Channel.Warning(c.NotifyURL()), none)
	}
}
