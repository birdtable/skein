package main

// doctor's questions of the ssh launcher's host: read-only, in batch mode, under the host
// keys already known (#4424).

import (
	"github.com/birdtable/skein/internal/adapters/launcher/ssh"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.SSHProbe, cmd.SSHNeeds = ssh.Probe, ssh.Needs
}
