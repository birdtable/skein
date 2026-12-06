package gitread

// Which of a clone's own config keys name a program a fetch or a checkout
// would run (#3518). The list of such keys is git's knowledge, not
// skein's: gitrun.Programs asks git for its own reading of the config,
// include.path followed, and answers each key of its table with its scope
// and its use. skein keeps only which of them it refuses, and its words.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
)

// programsOf is every setting of clone's own config, or its worktree's,
// whose use is one of uses: the scopes any agent whose worktree shares the
// clone's .git/config can write. The operator's global and system config are
// not read (gitrun reads no system file, and without a home no global one).
func programsOf(ctx context.Context, limit time.Duration, clone string, uses ...gitrun.Use) ([]gitrun.Setting, error) {
	g, err := statusGit(limit)
	if err != nil {
		return nil, err
	}
	all, err := g.Programs(ctx, clone)
	if err != nil {
		return nil, err
	}
	var out []gitrun.Setting
	for _, s := range all {
		if (s.Scope == "local" || s.Scope == "worktree") && slices.Contains(uses, s.Use) && !pinned(s.Key) {
			out = append(out, s)
		}
	}
	return out, nil
}

// pinned is a key of the table that is not refused: a remote's url and
// pushurl, which every clone sets and which name where a fetch goes, through
// a transport protocol.allow governs (that key is refused); core.fsmonitor
// and core.hooksPath, which every git skein runs pins off with -c.
func pinned(key string) bool {
	k := strings.ToLower(key)
	if k == "core.fsmonitor" || k == "core.hookspath" {
		return true
	}
	return strings.HasPrefix(k, "remote.") && (strings.HasSuffix(k, ".url") || strings.HasSuffix(k, ".pushurl"))
}

// refuseProgramConfig is nil unless the clone's own config, or its
// worktree's, sets a key that names a program a fetch would run, or where
// it goes (url.<base>.insteadOf, a proxy): gitrun.Programs' UseFetch. A
// fetch needs the operator's ssh and credentials, which live in global and
// system config and stay; a repo-local one is writable by any agent whose
// worktree shares the clone's .git/config, and the watch would run it as
// its own user, outside the agent's deny rules and skein's guards (#237).
//
// A refusal fails the fetch, and with it the phase read: the gate fails
// closed (R9), and the reason names the key so a person can remove it.
func refuseProgramConfig(ctx context.Context, limit time.Duration, clone string) error {
	set, err := programsOf(ctx, limit, clone, gitrun.UseFetch)
	switch {
	case err != nil:
		return fmt.Errorf("git fetch not run: the clone's config could not be read: %w", err)
	case len(set) > 0:
		return fmt.Errorf("git fetch not run: the clone's own config sets %s, which names a program; "+
			"remove it with git config --unset (the operator's ssh and credentials belong in global config)", set[0].Key)
	}
	return nil
}

// fetchPrograms is the UseFetch keys whose value git runs, by section and
// name: ssh's command, askpass, a proxy command, a credential helper, a
// remote's upload-pack, receive-pack or helper, a protocol allowed to start
// one (ext::), and gc's hook. The rest of UseFetch names where a fetch goes
// or as whom (url.<base>.insteadOf, credential.useHttpPath, a proxy), which
// a checkout never reaches.
func fetchPrograms(section string) []string {
	return map[string][]string{
		"core":       {"sshcommand", "askpass", "gitproxy", "alternaterefscommand"},
		"credential": {"helper"},
		"remote":     {"uploadpack", "receivepack", "vcs"},
		"protocol":   {"allow"},
		"gc":         {"recentobjectshook"},
	}[section]
}

// runsProgram is whether s names a program git runs: every UseCheckout and
// UseHook row does, and of UseFetch only fetchPrograms' keys.
func runsProgram(s gitrun.Setting) bool {
	if s.Use != gitrun.UseFetch {
		return true
	}
	k := strings.ToLower(s.Key)
	section, _, _ := strings.Cut(k, ".")
	return slices.Contains(fetchPrograms(section), k[strings.LastIndex(k, ".")+1:])
}

// RefuseCheckoutConfig is nil unless clone's own config, or its worktree's,
// sets a key that names a program a fetch or a checkout of it would run (a
// fetch's address alone, as url.<base>.insteadOf, is not refused here): a
// filter driver's smudge, clean or process, a merge driver, or a hook of
// git's config (hook.<name>.command), which core.hooksPath does not turn
// off. A fast-forward and a worktree add check files out, and skein would
// run that program as its own user (#663's proof: a
// filter.<name>.smudge in the roster clone ran on the fast-forward). The
// operator's global filters (git-lfs, say) stay. Its error names the key, so
// a person can remove it; a config it cannot read refuses too (R9).
func RefuseCheckoutConfig(ctx context.Context, clone string) error {
	set, err := programsOf(ctx, ShortTimeout(), clone, gitrun.UseFetch, gitrun.UseCheckout, gitrun.UseHook)
	set = slices.DeleteFunc(set, func(s gitrun.Setting) bool { return !runsProgram(s) })
	switch {
	case err != nil:
		return fmt.Errorf("its config could not be read: %w", err)
	case len(set) > 0:
		key := set[0].Key
		return fmt.Errorf("its own config sets %s, which names a program a checkout would run: remove it with git -C %s config --unset %s", key, clone, key)
	}
	return nil
}
