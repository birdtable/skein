// Package hostfacts reads, for doctor, what the WSL findings are made of: the
// state folder, each roster agent's clone, and /etc/wsl.conf. It sits between
// app/doctor, which reads nothing, and the roster and the files, so the
// surface calls neither.
package hostfacts

import (
	"context"
	"errors"
	"io/fs"
	"slices"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// WSLConfPath is the file WSL reads its boot and automount settings from.
const WSLConfPath = "/etc/wsl.conf"

// WSLInput is what doctor.WSL reads for the roster t under d: the state
// folder and each agent's clone, with what holds each as volume says, and conf's
// text, read by read, or why not.
// A file that is not there is "": WSL's systemd is off by default.
func WSLInput(t *roster.Tree, d paths.Dirs, read func(string) ([]byte, error), volume func(string) spec.VolumeReading) doctor.WSLInput {
	in := doctor.WSLInput{State: doctor.HeldFolder{Path: d.State, On: volume(d.State)}}
	t.Formation.AgentClones(d, func(_, _, main, _ string) bool {
		if !slices.ContainsFunc(in.Clones, func(c doctor.HeldFolder) bool { return c.Path == main }) {
			in.Clones = append(in.Clones, doctor.HeldFolder{Path: main, On: volume(main)})
		}
		return true
	})
	in.Conf, in.ConfUnread = Conf(read)
	return in
}

// Conf is /etc/wsl.conf's text as read gives it, "" for a file that is not there,
// or why it could not be read.
func Conf(read func(string) ([]byte, error)) (text, unread string) {
	b, err := read(WSLConfPath)
	switch {
	case err == nil:
		return string(b), ""
	case errors.Is(err, fs.ErrNotExist):
		return "", ""
	}
	return "", err.Error()
}

// Machine is what Findings reads of the machine and the runtime beside the roster.
type Machine struct {
	// WSL is whether the machine runs under WSL.
	WSL spec.Tri
	// ReadConf reads WSL's config file.
	ReadConf func(path string) ([]byte, error)
	// Volume is what holds a folder.
	Volume func(dir string) spec.VolumeReading
}

// Findings is a warning for each thing WSL makes wrong where m.WSL is Yes;
// what could not be read is unread, in the words of the finding, never a
// finding (R9). Nothing here is refused.
func Findings(t *roster.Tree, d paths.Dirs, m Machine) (warnings, unread []string) {
	switch m.WSL {
	case spec.Yes:
		found, not := doctor.WSL(WSLInput(t, d, m.ReadConf, m.Volume))
		for _, f := range found {
			warnings = append(warnings, f.Text+"; "+f.Fix)
		}
		unread = append(unread, not...)
	case spec.No: // not WSL: nothing to check
	case spec.Unread:
		unread = append(unread, "WSL: the kernel's version line was not read, so the WSL checks did not run")
	}
	return warnings, unread
}

// SSHInto adds to hosts the checks of the host machine.toml's ssh launcher reaches (chosen is
// the machine's Launcher.SSH), asked
// through probe for each program in needs, and to unread what could not be asked, in the words
// of the check (R9). Nothing where machine.toml chose no ssh launcher.
func SSHInto(ctx context.Context, chosen func() (string, bool), probe doctor.SSHProbe, needs []string, hosts *[]doctor.SSHHost, unread *[]string) {
	host, ok := chosen()
	if !ok {
		return
	}
	h := doctor.SSH(ctx, host, probe, needs)
	*hosts = append(*hosts, h)
	for _, c := range h.Checks {
		if c.Unread {
			*unread = append(*unread, "ssh "+host+" "+c.Name+": "+c.Detail)
		}
	}
}
