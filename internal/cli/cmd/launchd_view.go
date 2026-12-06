package cmd

// The view's launchd agent: launchd listens on view_addr and
// starts skein view --all when it is first asked, and the view leaves when
// idle. skein view by hand stays as it is.

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/view"
)

// viewLabel is the view's launchd agent, one per machine.
const viewLabel = "dev.skein.view"

// viewAgent is the view's unit and where its plist goes: the installed
// skein, never a candidate, on view_addr as ListenAddr checks it, so
// launchd binds a loopback IP and never a name.
func viewAgent(d paths.Dirs) (path string, u spec.ServiceUnit, err error) {
	addr, err := view.ListenAddr(viewAddr(d))
	if err != nil {
		return "", u, err
	}
	path, err = launchd().UnitFile(viewLabel)
	if err != nil {
		return "", u, err
	}
	state := d.State
	if state == "" {
		return "", u, errors.New("skein's state folder is not known, where the view logs")
	}
	bin, _ := installedSkein(d)
	env := launchdEnv(d)
	env["PATH"] = launchd().UnitPath(bin, os.Getenv("PATH")) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	return path, spec.ServiceUnit{Label: viewLabel, Skein: bin, Dir: state, Log: filepath.Join(state, "view.log"),
		Env: env, Args: []string{"view", "--all"}, Socket: addr}, nil
}

// viewUnit is setup's first line: the view's launchd agent installed through
// go-proc/service, which boots a changed one out and loads it again, and an
// unchanged, loaded one left. Nothing off macOS, Linux's systemd included.
// Each failure is said here, and the count returned.
func viewUnit(ctx context.Context, d paths.Dirs) int {
	if !launchdHere || systemdHere { // a socket agent is launchd's
		return 0
	}
	path, u, err := viewAgent(d) //nolint:contextcheck // view.ListenAddr makes its own context for its localhost lookup, 2 s long
	if err != nil {
		con.Info("%s", con.Attn("the view's launchd agent is not written: "+err.Error()))
		return 1
	}
	l := launchd()
	job, err := l.State(ctx, viewLabel)
	if err != nil {
		con.Info("%s", con.Attn("could not read whether "+viewLabel+" is loaded: "+err.Error()))
		return 1
	}
	if job.Installed && l.UnitHolds(path, l.Unit(u)) {
		return 0
	}
	con.Change("install %s  launchd listens on the view's address and starts skein view --all when asked; it leaves when idle", ui.Name(path))
	if con.DryRun() {
		return 0
	}
	if err := l.Install(ctx, u); err != nil {
		con.Info("%s", con.Attn("could not load "+viewLabel+": "+err.Error()))
		return 1
	}
	return 0
}
