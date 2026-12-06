package gitread

// A worktree's status through gitrun (A-01, #3517). git status runs the
// clean filter, or the process filter, of any driver an attribute names, and
// the driver's name is the repository's to choose, so no -c of skein's pins
// it away: a filter defined in the worktree's or the clone's own
// configuration would run as the operator, from the watch, outside every
// guard skein puts on an agent. gitrun.Status reads the configuration git
// will use first, include.path followed, and refuses a filter defined there,
// naming its key; only then does git status run, with no hook, no fsmonitor
// and no index written back.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
)

// MaxStatusTimeout is the longest one status read may take: gitrun ends
// any run past 10 seconds, so a longer [git] status_timeout is read as this
// (check warns of it).
const MaxStatusTimeout = 10 * time.Second

// gitAt is the git gitrun starts: the one on PATH, as an absolute path,
// since gitrun never searches PATH itself.
func gitAt() (string, error) {
	p, err := exec.LookPath("git")
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

// statusGit is a gitrun.Git whose every run ends within limit, at most
// MaxStatusTimeout.
func statusGit(limit time.Duration) (*gitrun.Git, error) {
	p, err := gitAt()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	return gitrun.New(p, gitrun.WithDeadline(min(limit, MaxStatusTimeout)))
}

// readStatus is dir's State through g: gitrun.Status first, which refuses a
// filter the repository's own configuration defines; then, for a tree it
// counts dirty, the dirty paths, after that same refusal has passed on the
// same tree.
func readStatus(ctx context.Context, g *gitrun.Git, dir string) (State, error) {
	st, err := g.Status(ctx, dir)
	if err != nil {
		return State{}, statusErr(err)
	}
	s := State{Branch: st.Branch}
	switch {
	case st.Detached:
		s.Branch, s.Why = "HEAD", detached
	case st.Upstream == "":
		s.Why = noUpstream
	case st.Ahead == nil:
		s.Why = "the branch's upstream is gone"
	default:
		s.Unpushed = st.Ahead
	}
	dirty := 0
	if st.Staged+st.Changed+st.Untracked+st.Unmerged > 0 {
		paths, err := dirtyPaths(ctx, g, dir, "normal")
		if err != nil {
			return State{}, statusErr(err)
		}
		dirty, s.Paths = len(paths), paths[:min(len(paths), MaxPaths)]
	}
	s.Dirty = &dirty
	return s, nil
}

// statusErr is a refused or failed status in words: a filter refused names
// its key (R5, R9), and is never read as clean.
func statusErr(err error) error {
	if nr, ok := errors.AsType[*gitrun.NotReady](err); ok && nr.Reason == gitrun.FilterConfig {
		return fmt.Errorf("git status not run: %s sets a filter git status would run (%w)", nr.Found, err)
	}
	return fmt.Errorf("git status: %w", err)
}

// dirtyPaths is each path git status names in dir, untracked as
// --untracked-files says ("normal" or "no"), in a hooks folder of its own
// that is empty; with only, each a value of gitrun's Path, the paths at or
// under them alone. Called only once gitrun.Status's read has refused a
// filter.
func dirtyPaths(ctx context.Context, g *gitrun.Git, dir, untracked string, only ...gitrun.Value) ([]string, error) {
	hooks, err := os.MkdirTemp("", "skein-nohooks-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(hooks) }() //nolint:errcheck // an empty folder left in TMPDIR changes no reading, so it never fails one
	in, err := gitrun.Path().Value(hooks)
	if err != nil {
		return nil, err
	}
	v := gitrun.Verb{
		Name: "status-paths",
		Args: []gitrun.Arg{gitrun.Word("status"), gitrun.Word("--porcelain=v1"), gitrun.Word("-z"), gitrun.Word("--no-renames"),
			gitrun.Word("--ignore-submodules=all"), gitrun.Word("--untracked-files=" + untracked)},
		Max:     4 << 20,
		Objects: true,
		Writes:  true,
	}
	if len(only) > 0 {
		v.Args = append(append(v.Args, gitrun.Word("--")), slots(len(only))...)
	}
	out, err := g.Run(ctx, dir, v, gitrun.Input{Hooks: in}, only...)
	if err != nil {
		return nil, err
	}
	return porcelainPaths(out), nil
}

// porcelainPaths reads git status --porcelain=v1 -z --no-renames: each
// entry "XY path", NUL-ended.
func porcelainPaths(out []byte) []string {
	var paths []string
	for e := range strings.SplitSeq(string(out), "\x00") {
		if len(e) > 3 {
			paths = append(paths, e[3:])
		}
	}
	return paths
}
