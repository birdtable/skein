package ssh

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The ssh launcher keeps the Launcher contract over a remote tmux in
// memory, every call one quoted remote line after ssh's options: what it
// started is listed by its labels and gone after a settled stop, a session
// a person made there is listed outside and never closed (R2), and an
// unsettled stop touches nothing (R3).
//
// What it costs when this fails: an agent on another machine is started,
// listed or stopped by rules the agents on this one are not held to.
func TestContract(t *testing.T) {
	t.Parallel()
	contract.Launcher(t, func(t *testing.T) contract.LauncherCase {
		t.Helper()
		remote := &remoteTmux{t: t, host: "box", sessions: map[string]map[string]string{}}
		rec := &recording{next: remote.run}
		l := &Launcher{Host: "box", Run: rec.run}
		return contract.LauncherCase{
			Launcher: l, Project: "acme", Agent: "builder-2", Runs: true,
			Command: spec.Command{Argv: []string{"claude", "--name", "builder-2"}, Dir: "/srv/acme"},
			Reached: rec.reached,
			PlantOutside: func() spec.Handle {
				remote.mu.Lock()
				defer remote.mu.Unlock()
				remote.sessions["acme_mine"] = map[string]string{}
				return spec.NewHandle(l.Name(), "mine", "acme_mine", handleState{Host: "box"})
			},
		}
	})
}
