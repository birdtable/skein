package cmd

// What doctor says of the host an agent starts on: a WSL machine
// whose state or clones sit off the distro's own disk, as on a Windows drive, or whose systemd is off. app/doctor words each finding with its fix, app/doctor/hostfacts
// reads the roster and wsl.conf, and this prints them as warnings. Nothing is refused, so doctor
// exits as it did.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/app/doctor/hostfacts"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// WSLConf reads WSL's config file; cmd/skein wires the machine adapter's. A
// test puts its own in its place, so none reads the machine's.
var WSLConf = func(string) ([]byte, error) { return nil, errNoWSLConf } //nolint:gochecknoglobals // wired by cmd/skein

// HostVolume is what holds a folder; cmd/skein wires the machine adapter's. A
// test puts its own in its place, so none asks the machine's mounts.
var HostVolume = func(string) spec.VolumeReading { //nolint:gochecknoglobals // wired by cmd/skein
	return spec.VolumeReading{Local: spec.Unread, Why: "no reader for volumes is wired"}
}

var errNoWSLConf = errors.New("no reader for wsl.conf is wired")

// readHost is readWorkspaces, then the host's findings.
func readHost(ctx context.Context, d paths.Dirs, file string, r *DoctorReport) {
	readWorkspaces(ctx, d, file, r)
	hostLaunchFindings(d, file, r)
}

// hostLaunchFindings adds to r the host findings of the roster at file, and
// what could not be read as unread. Nothing with no roster.
func hostLaunchFindings(d paths.Dirs, file string, r *DoctorReport) {
	t := loadedRoster(d, file)
	if t == nil {
		return
	}
	warn, unread := hostfacts.Findings(t, d, hostfacts.Machine{WSL: MachineInfo(d.State).WSL, ReadConf: WSLConf, Volume: HostVolume})
	r.Warnings, r.Unread = append(r.Warnings, warn...), append(r.Unread, unread...)
}
