package formation

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Setup is a repo's setup step, [repos."owner/name".setup]: the project's
// own command, run in an agent's worktree under a machine.toml job, when
// the worktree is new and, where the step says so, when files it names
// change. skein keeps no cache, install or store of its own: a step that
// wants one shared names it in Env (a package manager's store, GOCACHE).
// Every program word is the roster's (R7).
type Setup struct {
	// Run is the command, as its words, run in the worktree under skein job.
	Run []string `toml:"run"`
	// Job is the machine.toml job whose slot Run takes: a setup is
	// budgeted like any heavy run.
	Job string `toml:"job"`
	// When is when Run runs: "create", in a worktree it has not run in,
	// and "change", once the hash of Inputs differs from its last run's.
	When []string `toml:"when"`
	// Inputs are the files whose change runs it again, relative to the
	// repo, in order: their hash is all skein records of them.
	Inputs []string `toml:"inputs"`
	// Env is set for Run, over the environment it is run in.
	Env map[string]string `toml:"env"`
}

// The values When takes.
const (
	SetupOnCreate = "create"
	SetupOnChange = "change"
)

// envName is a variable's name as a shell takes it.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// RepoSetup is repo's setup step, nil when it has none.
func (f *Formation) RepoSetup(repo string) *Setup { return f.Repos[repo].Setup }

// checkSetup is what is wrong with repo's setup step: a step that runs
// nothing, in no job or at no time, a when it does not know, a change with
// no inputs, an input that leaves the repo and an env name a shell would
// not take.
func (f *Formation) checkSetup(repo string) []error {
	s := f.Repos[repo].Setup
	if s == nil {
		return nil
	}
	at := f.line("repos." + repo + ".setup")
	var errs []error
	bad := func(format string, a ...any) {
		errs = append(errs, f.errAt(at, "[repos.%q.setup] %s", repo, fmt.Sprintf(format, a...)))
	}
	for _, k := range []struct {
		key string
		n   int
	}{{"run", len(s.Run)}, {"job", len(s.Job)}, {"when", len(s.When)}} {
		if k.n == 0 {
			bad("%s is empty: a setup step runs a command, in a job's slot, at %q, %q or both", k.key, SetupOnCreate, SetupOnChange)
		}
	}
	for _, w := range s.When {
		if w != SetupOnCreate && w != SetupOnChange {
			bad("when %q is not %q or %q", w, SetupOnCreate, SetupOnChange)
		}
	}
	if slices.Contains(s.When, SetupOnChange) && len(s.Inputs) == 0 {
		bad("when %q names no inputs: list the files whose change runs it again", SetupOnChange)
	}
	for _, p := range s.Inputs {
		if !filepath.IsLocal(p) || filepath.Clean(p) != p || strings.Contains(p, `\`) {
			bad("%q is not a path inside the repo: relative, clean, with / and no ..", p)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(s.Env)) {
		if !envName.MatchString(k) {
			bad("env %q is not a variable's name: letters, digits and _, not starting with a digit", k)
		}
	}
	return errs
}
