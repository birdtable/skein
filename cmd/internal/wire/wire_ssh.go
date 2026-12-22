package wire

// doctor's questions of the ssh launcher's host: read-only, in batch mode, under the host
// keys already known.

import (
	"github.com/birdtable/skein/internal/adapters/launcher/ssh"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func wireSSH() {
	cmd.SSHProbe, cmd.SSHNeeds = ssh.Probe, ssh.Needs
}
