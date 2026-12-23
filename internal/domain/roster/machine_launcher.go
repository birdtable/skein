package roster

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// localLaunchers are the launchers of this machine [launcher] may name over
// the roster's: the roster's own list, which this package can't import, and a
// test holds the two equal.
func localLaunchers() []string { return []string{"tmux", "superset", "orca", "claude"} }

// MachineLauncher is the launcher of this machine [launcher] names over the
// roster's, "" where it names none. ssh is none: no start runs over it.
func (c Machine) MachineLauncher() string {
	if c.Launcher.Kind == LauncherSSH {
		return ""
	}
	return c.Launcher.Kind
}

// check is what is wrong with [launcher], nil for nothing: a kind that is no
// launcher, a host with no ssh to reach it, an ssh launcher with no host, and
// a host ssh would read as an option or that holds a space.
func (l Launcher) check() error {
	switch {
	case l == Launcher{}:
		return nil
	case l.Kind == "":
		return errors.New("launcher.kind is not set: a host is the ssh launcher's, kind = \"ssh\"")
	case l.Kind != LauncherSSH && !slices.Contains(localLaunchers(), l.Kind):
		return fmt.Errorf("launcher.kind %q is not one of %s, %s", l.Kind, strings.Join(localLaunchers(), ", "), LauncherSSH)
	case l.Kind != LauncherSSH && l.Host != "":
		return fmt.Errorf("launcher.host is the ssh launcher's: %s runs on this machine", l.Kind)
	case l.Kind != LauncherSSH:
		return nil
	case l.Host == "":
		return errors.New("launcher.host is not set: the ssh launcher needs the host it reaches")
	case strings.HasPrefix(l.Host, "-") || strings.ContainsFunc(l.Host, unicode.IsSpace):
		return fmt.Errorf("launcher.host %q is not a host: it begins with a dash or holds a space", l.Host)
	}
	return nil
}
