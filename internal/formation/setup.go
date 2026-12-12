package formation

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Setup is a repo's setup step, [repos."owner/name".setup]: the
// project's own command that makes its ignored folders (an install), run
// once per hash of the files it reads and cloned copy-on-write into each
// worktree from there. Every program word is the roster's (R7).
type Setup struct {
	// Run is the command, as its words, run in a worktree under skein job.
	Run []string `toml:"run"`
	// Inputs are the files the hash reads, relative to the repo, in order:
	// the same hash is the same install.
	Inputs []string `toml:"inputs"`
	// Outputs are the folders Run makes, relative to the repo: what is
	// kept once per hash and cloned into each worktree. Each must be one
	// git ignores, so a clone leaves the tree clean (R3).
	Outputs []string `toml:"outputs"`
	// Job is the machine.toml job whose slot Run takes: a build is
	// budgeted like any heavy run.
	Job string `toml:"job"`
	// Refuse are Bash(...) rules for the commands that remake Outputs by
	// hand: the hook refuses one while the outputs match the inputs, and
	// names skein warm while they do not.
	Refuse []string `toml:"refuse"`
	// Why is the roster's own reason, said with a refusal.
	Why string `toml:"why"`
}

// RepoSetup is repo's setup step, nil when it has none.
func (f *Formation) RepoSetup(repo string) *Setup { return f.Repos[repo].Setup }

// checkSetup is what is wrong with repo's setup step: a step that runs
// nothing, keeps nothing or hashes nothing, a path that leaves the repo,
// and a refuse rule that is not Bash(...) and so matches nothing.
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
	}{{"run", len(s.Run)}, {"inputs", len(s.Inputs)}, {"outputs", len(s.Outputs)}, {"job", len(s.Job)}} {
		if k.n == 0 {
			bad("%s is empty: a setup step runs a command in a job's slot, hashes the files it reads and keeps the folders it makes", k.key)
		}
	}
	for _, p := range append(append([]string{}, s.Inputs...), s.Outputs...) {
		if !filepath.IsLocal(p) || filepath.Clean(p) != p || strings.Contains(p, `\`) {
			bad("%q is not a path inside the repo: relative, clean, with / and no ..", p)
		}
	}
	for _, r := range s.Refuse {
		inner, ok := strings.CutPrefix(r, "Bash(")
		if !ok || !strings.HasSuffix(inner, ")") || strings.TrimSpace(strings.TrimSuffix(inner, ")")) == "" {
			bad("refuse %q is not a Bash(...) rule with a command, so it matches nothing", r)
		}
	}
	return errs
}
