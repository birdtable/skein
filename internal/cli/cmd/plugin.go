package cmd

// Which skein the plugin's hooks run. The machine's plugin, shared
// by every project, names the installed skein, and only the installed
// skein writes it. Another binary, a build from a branch or an e2e
// candidate, writes a plugin of its own for the agents it starts, so it
// never repoints another fleet's hooks at itself.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/app/httphook"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// resolved is p by its real path, or p as given when that can't be read.
func resolved(p string) string { return programs.Real(p) }

// pluginRuns is the skein the plugin at dir runs.
func pluginRuns(dir string) (string, error) {
	b, err := machine.ReadHooks(spec.Wired.Runtime("").Plugin.HooksFile(dir))
	if err != nil {
		return "", err
	}
	p, err := spec.Wired.Runtime("").Plugin.BinaryIn(b)
	if err != nil {
		return "", fmt.Errorf("%s: %w", spec.Wired.Runtime("").Plugin.HooksFile(dir), err)
	}
	return p, nil
}

// installedSkein is the skein the machine's plugin is to run, and where it
// was named: machine.toml's [skein] path; else the skein on PATH; else the
// binary the machine's plugin names, while it is there, so a binary run on
// a narrow PATH does not take itself for the installed one; else the
// running binary, as on a fresh machine.
var installedSkein = func(d paths.Dirs) (path, from string) { //nolint:gochecknoglobals // test seam: a test puts its own in its place
	if mp, err := machine.ConfigPath(d); err == nil {
		if c, err := rostertree.ReadMachine(mp); err == nil && c.Skein.Path != "" {
			return resolved(c.Skein.Path), fromSkeinPath
		}
	}
	if p := machine.OnPATH("skein"); p != "" {
		return resolved(p), "PATH"
	}
	if dir, err := pluginDir(d); err == nil {
		if p, err := pluginRuns(dir); err == nil && machine.Runnable(p) {
			return resolved(p), "the machine's plugin"
		}
	}
	return resolved(skeinPath()), "the running binary"
}

// fromSkeinPath is installedSkein's word for machine.toml's [skein] path.
const fromSkeinPath = "machine.toml [skein] path"

// errNoInstalled is why no plugin may be written: machine.toml's [skein]
// path names a file that does not run. It fails closed, never falling
// through to the skein on PATH, which the key is there to rule out.
func errNoInstalled(d paths.Dirs) error {
	if p, from := installedSkein(d); from == fromSkeinPath && !machine.Runnable(p) {
		return fmt.Errorf("machine.toml [skein] path names %s, which does not run: install skein there, or set the path to the installed one", p)
	}
	return nil
}

// startPlugin is the plugin this binary's starts pass: the machine's when
// it is the installed skein, else its own, named for its path, and own
// true.
func startPlugin(d paths.Dirs) (dir string, own bool, err error) {
	if err := errNoInstalled(d); err != nil {
		return "", false, err
	}
	machineDir, err := pluginDir(d)
	if err != nil {
		return "", false, err
	}
	self := resolved(skeinPath())
	if installed, _ := installedSkein(d); self == installed {
		return machineDir, false, nil
	}
	sum := sha256.Sum256([]byte(self))
	return machineDir + "-" + hex.EncodeToString(sum[:])[:12], true, nil
}

// DoctorPlugin is which skein the plugins run: the installed one and where
// it was named, the one the machine's plugin names, and each candidate's
// own plugin.
type DoctorPlugin struct {
	Installed  string            `json:"installed"`
	From       string            `json:"from"`
	Machine    string            `json:"machine,omitempty"`
	Unread     string            `json:"unread,omitempty"`
	Candidates []DoctorCandidate `json:"candidates"`
	// HTTPHook is how [engine] http_hook stands, in words.
	HTTPHook string `json:"http_hook"`
}

// DoctorCandidate is a candidate binary's own plugin.
type DoctorCandidate struct {
	Dir    string `json:"dir"`
	Binary string `json:"binary"`
	Gone   bool   `json:"gone"`
}

// readPlugins reads which skein the machine's plugin and each candidate's
// run.
func readPlugins(ctx context.Context, d paths.Dirs) DoctorPlugin {
	r := DoctorPlugin{Candidates: []DoctorCandidate{}, HTTPHook: httpHookWords(ctx, d)}
	r.Installed, r.From = installedSkein(d)
	dir, err := pluginDir(d)
	if err != nil {
		r.Unread = err.Error()
		return r
	}
	switch p, err := pluginRuns(dir); {
	case err == nil:
		r.Machine = p
	case !errors.Is(err, fs.ErrNotExist):
		r.Unread = err.Error()
	}
	own, _ := filepath.Glob(dir + "-*")
	for _, d := range own {
		if httphook.IsFolder(d) {
			continue // a candidate's own, listed by the plugin beside it
		}
		p, err := pluginRuns(d)
		if err != nil {
			continue
		}
		r.Candidates = append(r.Candidates, DoctorCandidate{Dir: d, Binary: p, Gone: !machine.Runnable(p)})
	}
	return r
}

// pluginWarnings are what is wrong with r: a machine plugin that runs
// another skein than the installed one, and a candidate's plugin whose
// binary is gone.
func pluginWarnings(d paths.Dirs, r DoctorPlugin) []string {
	var out []string
	if err := errNoInstalled(d); err != nil {
		out = append(out, err.Error())
	}
	if r.Machine != "" && resolved(r.Machine) != r.Installed {
		out = append(out, fmt.Sprintf("the machine's plugin runs %s, not the installed skein %s (named by %s): skein fleet init from %s writes it back",
			r.Machine, r.Installed, r.From, r.Installed))
	}
	for _, c := range r.Candidates {
		if c.Gone {
			out = append(out, fmt.Sprintf("%s runs %s, which is gone: an agent started with that plugin has no hooks until skein starts it again", filepath.Base(c.Dir), c.Binary))
		}
	}
	return out
}

// ownPluginLine is the plan's word for a start with this binary's own
// plugin.
func ownPluginLine(d paths.Dirs, dir string) string {
	installed, from := installedSkein(d)
	return fmt.Sprintf("this binary is not the installed skein %s (named by %s): its starts get its own plugin %s, and the machine's is left as it is", installed, from, strings.TrimSpace(dir))
}

// ownPluginStarts is, for each agent p starts, that it starts with this
// binary's own plugin, when this binary is not the installed skein.
func ownPluginStarts(d paths.Dirs, p plan.Plan) []string {
	dir, own, err := startPlugin(d)
	if err != nil || !own {
		return nil
	}
	var out []string
	for _, a := range p.Actions {
		if a.Starts() {
			out = append(out, fmt.Sprintf("%s starts with this binary's own plugin %s, not the machine's", a.Agent, dir))
		}
	}
	return out
}
