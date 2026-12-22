package gitread

// What the hooks read from a main clone's default branch on the remote, and
// what a push would carry. Every call but Fetch only reads. Fetch updates
// the clone's remote-tracking refs and nothing else: never the work tree,
// never a branch, never the index.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// StopGrace is how long git has, told to stop at its timeout, to take its
// lock files away before it is killed: gitrun's grace for a verb with a
// Deadline of its own, as a fetch's is.
const StopGrace = 5 * time.Second

// DefaultRef is the remote's default branch as a clone made by git clone
// tracks it.
const DefaultRef = "origin/HEAD"

// DefaultFetchTimeout is how long one fetch of the remote may take before
// it is tried once more, and then the reading is unread (D6). 2 seconds,
// one try, timed out at this box's load of 20 to 40, and with no fresh phase
// cache the push and ask guards denied everything until a fetch got through
// machine.toml's [git] fetch_timeout sets it.
const DefaultFetchTimeout = 15 * time.Second

// fetchTimeout is what SetFetchTimeout set, 0 for the default.
var fetchTimeout atomic.Int64

// SetFetchTimeout sets how long one fetch may take; d <= 0 is the default.
func SetFetchTimeout(d time.Duration) { fetchTimeout.Store(int64(max(d, 0))) }

// FetchTimeout is how long one fetch may take now.
func FetchTimeout() time.Duration {
	if d := time.Duration(fetchTimeout.Load()); d > 0 {
		return d
	}
	return DefaultFetchTimeout
}

// shortTimeout is what SetTimeout set, 0 for the default.
var shortTimeout atomic.Int64

// SetTimeout sets how long one of the short reads may take; d <= 0 is the
// default. A test's TestMain sets it long: a read that ran past three
// seconds at a load of 19 measured the machine, not the code (#211). The
// production bound stays DefaultTimeout.
func SetTimeout(d time.Duration) { shortTimeout.Store(int64(max(d, 0))) }

// ShortTimeout is how long one of the short reads may take now.
func ShortTimeout() time.Duration {
	if d := time.Duration(shortTimeout.Load()); d > 0 {
		return d
	}
	return DefaultTimeout
}

// MaxShow is the most read back of one file: a run log or a phase file.
const MaxShow = 4 << 20

// ErrTooLarge is a file past MaxShow.
var ErrTooLarge = errors.New("the file is larger than skein reads")

// gitAfter is the timer every limit of within() waits on: time.After, and
// in a test one it fires by hand, so the test waits no real seconds. A
// bubble of testing/synctest can't stand in: git runs outside it.
var gitAfter = time.After //nolint:gochecknoglobals // test seam: a test fires the timer by hand

// Fetch updates clone's origin remote-tracking refs, within FetchTimeout,
// and once more when its own limit ended the first try. A deadline the
// caller set is its own, and not tried again.
func Fetch(ctx context.Context, clone string) error {
	limit := FetchTimeout()
	err := fetchOnce(ctx, limit, clone)
	if err != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		err = fetchOnce(ctx, limit, clone)
		if err != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = fmt.Errorf("git fetch did not answer within %s, twice: the remote is slow to read", limit)
		}
	}
	err = withWhere(ctx, clone, markDenied(err))
	// a caller's own deadline or cancel says nothing of the clone
	if ctx.Err() == nil {
		RecordFetch(clone, err, time.Now())
	}
	return err
}

// fetchOnce is one try of Fetch: the config check, then the fetch, each
// within limit. The fetch is a Deadline verb, so at the limit gitrun ends it
// through go-proc: on Unix git's tree is sent SIGTERM and given gitrun's
// grace, as long as StopGrace, to remove the lock files it holds, then
// killed; on Windows, where go-proc holds no grace for a run without a
// console, the tree is ended at once. Killed outright, a fetch
// past FetchTimeout on a loaded machine left refs/remotes/origin/HEAD.lock
// in the live trial's clone, and a lock left on a branch's ref makes every
// later fetch fail, the phase unread, and every push and question denied
// until a person removes it. The fetch logs in as the account
// (gitrun's Login): its global credential helpers alone, never one of the
// clone's own config, nor one a GIT_CONFIG_ variable of this process names;
// an account whose config names a hook logs in with its helpers
// alone (loginWrite).
func fetchOnce(ctx context.Context, limit time.Duration, clone string) error {
	if err := refuseProgramConfig(ctx, limit, clone); err != nil {
		return err
	}
	// gitrun's own fetch never recurses into a submodule, and refuses a
	// caller's word on it either way
	v := gitrun.Verb{Name: "fetch", Args: words("fetch", "--quiet", "--no-tags", "origin"), Max: maxRead, Writes: true,
		Transports: transports(), Login: true, Deadline: max(limit, MaxStatusTimeout)}
	var vals []gitrun.Value
	// Only the default branch: a stale lock on any other ref made a full
	// fetch fail and the phase unreadable (#408). A clone whose origin/HEAD
	// is not set fetches every ref, as before.
	if b, ok := defaultBranchName(ctx, limit, clone); ok {
		if val, err := rev(b); err == nil {
			v.Args = append(v.Args, gitrun.Slot(gitrun.Rev()))
			vals = append(vals, val)
		}
	}
	_, err := loginWrite(ctx, limit, clone, v, loginEnv(ctx), vals...)
	return err
}

// defaultBranchName is the branch origin/HEAD points at, "main" for
// refs/remotes/origin/main, and false when the clone sets none. It is kept
// on the clone's git files (gitFiles), as ArmReads.Default is, so a fetch
// whose clone's refs stand starts no git to name its branch.
func defaultBranchName(ctx context.Context, limit time.Duration, clone string) (string, bool) {
	d, err := keptIn(&defaults, "default", clone, clone, nil, func() (defaultRead, error) {
		name, at, err := defaultRef(ctx, limit, clone)
		return defaultRead{name, at}, err
	})
	name := d.Name
	if err != nil {
		return "", false
	}
	if name == "" {
		// for-each-ref lists no origin/HEAD whose branch is gone: its
		// file still names it, as symbolic-ref read it
		name = danglingDefault(ctx, limit, clone)
	}
	b, ok := strings.CutPrefix(name, "origin/")
	if !ok || b == "" || strings.HasPrefix(b, "-") {
		return "", false
	}
	return b, true
}

// FetchIfOld is Fetch unless clone was fetched within age, by FETCH_HEAD's
// mtime, so agents booting at once make one fetch between them. It returns
// when the clone last fetched (zero when it never has), and Fetch's error.
func FetchIfOld(ctx context.Context, clone string, age time.Duration, now time.Time) (time.Time, error) {
	last := fetchedAt(clone)
	// A fetch that failed still touches FETCH_HEAD, so a clone whose last
	// fetch failed is fetched again: its mtime is no proof that it answered
	// (#593: a refused login must not read as a fresh clone).
	if _, failed := ReadFetchFailure(clone); !failed && !last.IsZero() && now.Sub(last) < age {
		return last, nil
	}
	if err := Fetch(ctx, clone); err != nil {
		return last, err
	}
	return now, nil
}

func fetchedAt(clone string) time.Time {
	st, err := os.Stat(filepath.Join(clone, ".git", "FETCH_HEAD"))
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// DefaultBranch is spec.Git over a main clone's DefaultRef, and over a
// worktree's own status (gitread.go).
type DefaultBranch struct{}

var _ spec.Git = DefaultBranch{}

// Root is spec.Git's Root: Root.
func (DefaultBranch) Root(ctx context.Context, dir string) (string, error) { return Root(ctx, dir) }

// FetchIfOld is FetchIfOld.
func (DefaultBranch) FetchIfOld(ctx context.Context, clone string, age time.Duration, now time.Time) (time.Time, error) {
	return FetchIfOld(ctx, clone, age, now)
}

// Files are the paths under dir at DefaultRef.
func (DefaultBranch) Files(ctx context.Context, clone, dir string) ([]string, error) {
	return Files(ctx, clone, DefaultRef, dir)
}

// Show is file at DefaultRef.
func (DefaultBranch) Show(ctx context.Context, clone, file string) ([]byte, error) {
	return Show(ctx, clone, DefaultRef, file)
}

// Blobs are the files under dir at DefaultRef, with their blob ids.
func (DefaultBranch) Blobs(ctx context.Context, clone, dir string) (map[string]string, error) {
	return Blobs(ctx, clone, DefaultRef, dir)
}

// Blame is file at DefaultRef, line by line.
func (DefaultBranch) Blame(ctx context.Context, clone, file string) ([]spec.Blamed, error) {
	return Blame(ctx, clone, DefaultRef, file)
}

// danglingDefault is the branch clone's refs/remotes/origin/HEAD file
// names, as origin/<branch>, "" where there is none to read.
func danglingDefault(ctx context.Context, limit time.Duration, clone string) string {
	out, err := read(ctx, limit, clone, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "refs", "remotes", "origin", "HEAD"))
	if err != nil {
		return ""
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: refs/remotes/")
	if !ok {
		return ""
	}
	return ref
}

// Show is file at ref in clone, read by its object name from the tree's
// listing (gitrun's Blob): the path never enters git's argv. A file the
// ref does not hold is an error that is fs.ErrNotExist; a clone that is
// not there is an error that is not.
func Show(ctx context.Context, clone, ref, file string) ([]byte, error) {
	if strings.HasPrefix(ref, "-") || strings.Contains(file, "..") {
		return nil, fmt.Errorf("%q:%q is not a ref and a path skein reads", ref, file)
	}
	out, err := within(ctx, ShortTimeout(), "show", func(ctx context.Context, g *gitrun.Git) ([]byte, error) {
		return g.Blob(ctx, folder(clone), ref, strings.TrimPrefix(file, "/"))
	})
	switch {
	case errors.Is(err, gitrun.ErrPastCap):
		return nil, ErrTooLarge
	case errors.Is(err, fs.ErrNotExist) && lacks(err):
		return nil, notThere(fmt.Sprintf("git show: path '%s' does not exist in '%s'", strings.TrimPrefix(file, "/"), ref))
	case errors.Is(err, fs.ErrNotExist):
		return nil, errors.New("git show: there is no clone to read yet") // not fs.ErrNotExist: a missing clone is unread, never a clone without the file
	case err != nil:
		return nil, flippedBare(ctx, clone, err)
	case len(out) > MaxShow:
		return nil, ErrTooLarge
	}
	return out, nil
}

// flippedBare says what err's cause is where clone has a work tree and
// core.bare=true: git then answers "not the top of its git repository" to
// every read, which names nothing. Any other err comes back as it was.
func flippedBare(ctx context.Context, clone string, err error) error {
	if !BareWithWorkTree(ctx, clone) {
		return err
	}
	return fmt.Errorf("%s: %w", workspace.BareLine(clone), err)
}

// lacks is whether err is gitrun's answer for a path the tree's listing
// does not hold, and not a missing clone's folder, which is
// fs.ErrNotExist too.
func lacks(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe) && pe.Op == "blob"
}

// notThere is a file the ref does not hold, said as git says it: it is
// fs.ErrNotExist, so a reader tells a missing file from a failed read
// (the script lists).
type notThere string

func (e notThere) Error() string { return string(e) }

// Unwrap is fs.ErrNotExist.
func (notThere) Unwrap() error { return fs.ErrNotExist }

// under is each entry of ref's tree in clone below the folder dir, as
// gitrun's Files lists them, sorted as git lists them.
func under(ctx context.Context, clone, ref, dir string) ([]gitrun.Entry, error) {
	if strings.HasPrefix(ref, "-") || strings.Contains(dir, "..") {
		return nil, fmt.Errorf("%q:%q is not a ref and a folder skein reads", ref, dir)
	}
	all, err := within(ctx, ShortTimeout(), "ls-tree", func(ctx context.Context, g *gitrun.Git) ([]gitrun.Entry, error) {
		return g.Files(ctx, folder(clone), ref)
	})
	if err != nil {
		return nil, err
	}
	prefix := strings.Trim(dir, "/") + "/"
	if prefix == "/" {
		prefix = "" // the repo's root
	}
	var out []gitrun.Entry
	for _, e := range all {
		if strings.HasPrefix(e.Path, prefix) {
			out = append(out, e)
		}
	}
	return out, nil
}

// Files are the paths under dir at ref in clone, sorted as git lists them.
func Files(ctx context.Context, clone, ref, dir string) ([]string, error) {
	es, err := under(ctx, clone, ref, dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Path)
	}
	return out, nil
}

// Blobs are the files under dir at ref in clone, each with its blob's id:
// a file whose id is the one read last has not changed.
func Blobs(ctx context.Context, clone, ref, dir string) (map[string]string, error) {
	es, err := under(ctx, clone, ref, dir)
	if err != nil {
		return nil, err
	}
	blobs := map[string]string{}
	for _, e := range es {
		if !e.Submodule {
			blobs[e.Path] = e.Object
		}
	}
	return blobs, nil
}

// MaxBlame is the most lines Blame reads of one file.
const MaxBlame = 20_000

// Blame is file at ref in clone, line by line, each with its commit's
// time: gitrun's Blame, which runs no textconv program, then each commit's
// committer time, read with rev-list.
func Blame(ctx context.Context, clone, ref, file string) ([]spec.Blamed, error) {
	if strings.HasPrefix(ref, "-") || strings.Contains(file, "..") {
		return nil, fmt.Errorf("%q:%q is not a ref and a path skein reads", ref, file)
	}
	ls, err := within(ctx, ShortTimeout(), "blame", func(ctx context.Context, g *gitrun.Git) ([]gitrun.Line, error) {
		return g.Blame(ctx, folder(clone), ref, strings.TrimPrefix(file, "/"))
	})
	if err != nil {
		return nil, err
	}
	if len(ls) > MaxBlame {
		return nil, ErrTooLarge
	}
	var commits []string
	for _, l := range ls {
		if !slices.Contains(commits, l.Commit) {
			commits = append(commits, l.Commit)
		}
	}
	at, err := committed(ctx, clone, commits)
	if err != nil {
		return nil, err
	}
	bl := make([]spec.Blamed, 0, len(ls))
	for _, l := range ls {
		bl = append(bl, spec.Blamed{Text: l.Text, At: at[l.Commit]})
	}
	return bl, nil
}

// committed is the committer time of each of commits, full object names,
// in clone: rev-list --no-walk, handed them on its stdin.
func committed(ctx context.Context, clone string, commits []string) (map[string]time.Time, error) {
	at := map[string]time.Time{}
	if len(commits) == 0 {
		return at, nil
	}
	v := verb("rev-list", words("rev-list", "--stdin", "--no-walk=unsorted", "--no-commit-header", "--format=%H %ct")...)
	v.Stdin, v.Objects = true, true
	out, err := within(ctx, ShortTimeout(), "rev-list", func(ctx context.Context, g *gitrun.Git) ([]byte, error) {
		return g.Run(ctx, folder(clone), v, gitrun.Input{Stdin: []byte(strings.Join(commits, "\n") + "\n")})
	})
	if err != nil {
		return nil, err
	}
	for _, l := range lines(out) {
		id, sec, ok := strings.Cut(l, " ")
		if n, err := strconv.ParseInt(sec, 10, 64); ok && err == nil {
			at[id] = time.Unix(n, 0).UTC()
		}
	}
	return at, nil
}

// Outgoing are the paths the commits a push from dir would carry change:
// those since the upstream, or since the remote's default branch when the
// branch has no upstream yet.
func Outgoing(ctx context.Context, dir string) ([]string, error) {
	base := DefaultRef
	if out, err := git(ctx, ShortTimeout(), dir, verb("rev-parse", words("rev-parse", "--verify", "--quiet", "@{upstream}")...)); err == nil {
		base = strings.TrimSpace(string(out))
	}
	return names(ctx, dir, base, "HEAD")
}

// names are the paths that differ between where head left base and head,
// sorted: gitrun's Changed, which runs no diff program.
func names(ctx context.Context, dir, base, head string) ([]string, error) {
	return within(ctx, ShortTimeout(), "diff", func(ctx context.Context, g *gitrun.Git) ([]string, error) {
		return g.Changed(ctx, folder(dir), base, head)
	})
}

// Changed are the paths src carries past the default branch: the diff from
// where src left origin's default branch (the remote-tracking ref, which a
// stale fetch only makes older, so the list only grows) to src itself. It is
// what a push of src to that branch lands, whatever dir's own branch or
// upstream is. Renames are not followed, so a move out of code lists the old
// path too.
func Changed(ctx context.Context, dir, src string) ([]string, error) {
	if src == "" || strings.HasPrefix(src, "-") {
		return nil, fmt.Errorf("%q is not a ref skein reads", src)
	}
	return names(ctx, dir, DefaultRef, src)
}

// Remote is dir's origin as owner/name, read from its URL as the clone's
// config sets it: an https, ssh or scp-style address, with or without .git.
func Remote(ctx context.Context, dir string) (string, error) {
	u, err := originURL(ctx, dir)
	if err != nil {
		return "", err
	}
	return RepoOf(u)
}

// originURL is dir's origin's URL as its config sets it, no insteadOf
// applied (gitrun's RemoteURL).
func originURL(ctx context.Context, dir string) (string, error) {
	return within(ctx, ShortTimeout(), "remote", func(ctx context.Context, g *gitrun.Git) (string, error) {
		return g.RemoteURL(ctx, folder(dir), "origin")
	})
}

// RepoOf is a remote URL's owner/name.
func RepoOf(url string) (string, error) {
	u := strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git")
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
		if j := strings.Index(u, "/"); j >= 0 {
			u = u[j+1:]
		} else {
			u = ""
		}
	} else if _, after, ok := strings.Cut(u, ":"); ok {
		u = after
	} else {
		return "", fmt.Errorf("%q is a local path, not a remote", url)
	}
	parts := strings.Split(strings.Trim(u, "/"), "/")
	if len(parts) < 2 || parts[len(parts)-2] == "" || parts[len(parts)-1] == "" {
		return "", fmt.Errorf("%q names no owner/name", url)
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1], nil
}

func lines(out []byte) []string {
	var l []string
	for s := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			l = append(l, s)
		}
	}
	return l
}

// Root is the root of dir's repository, which Claude keys a folder's trust
// on: the main checkout's, for a worktree wherever it sits, the parent of
// git's common folder.
func Root(ctx context.Context, dir string) (string, error) {
	common, err := CommonDir(ctx, dir)
	if err != nil {
		return "", err
	}
	if filepath.Base(common) != ".git" {
		return "", fmt.Errorf("%s is a bare repository, which no session runs in", common)
	}
	return filepath.Dir(common), nil
}

// WorktreeMove moves the linked worktree at from to to, which git keeps
// recorded in its repository. The branch the worktree has checked out stays
// as it is. It is the one write here, for skein rename.
//
// git runs in the repository's main checkout, or in its git folder where it
// has none, never in from: Windows moves no folder a running program stands
// in ("Permission denied").
func WorktreeMove(ctx context.Context, from, to string) error {
	in, bare, err := moveFrom(ctx, from)
	if err != nil {
		return fmt.Errorf("git worktree move: %w", err)
	}
	v := gitrun.Verb{Name: "worktree-move", Args: append(words("worktree", "move", "--"), gitrun.Slot(gitrun.Path()), gitrun.Slot(gitrun.Path())),
		Max: maxRead, Writes: true, Bare: bare, NoAccount: true} // nothing of the account's config, whose hooks gitrun refuses
	a, err := gitrun.Path().Value(folder(from))
	if err != nil {
		return fmt.Errorf("git worktree move: %w", err)
	}
	b, err := gitrun.Path().Value(folder(to))
	if err != nil {
		return fmt.Errorf("git worktree move: %w", err)
	}
	_, err = writeVerb(ctx, ShortTimeout(), in, v, nil, a, b)
	return err
}

// moveFrom is the folder a worktree move of dir runs in: the main checkout
// of dir's repository, or, where its git folder is no checkout's .git (a bare
// repository, a --separate-git-dir), that folder, bare: gitrun then names it
// to git, which takes none it finds itself (safe.bareRepository=explicit).
func moveFrom(ctx context.Context, dir string) (in string, bare bool, err error) {
	common, err := CommonDir(ctx, dir)
	if err != nil {
		return "", false, err
	}
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common), false, nil
	}
	return common, true, nil
}

// DefaultName is the branch dir's origin/HEAD points at, "main" for
// refs/remotes/origin/main, read-only.
func DefaultName(ctx context.Context, dir string) (string, error) {
	b, ok := defaultBranchName(ctx, ShortTimeout(), dir)
	if !ok {
		return "", fmt.Errorf("%s sets no default branch (origin/HEAD)", dir)
	}
	return b, nil
}

// A Commit is a commit and its tree. It is spec.Commit, so a layer above
// the adapters can name it without importing this package.
type Commit = spec.Commit

// Recent are the first-parent commits from ref back, newest first, at most n,
// each with its tree: what the landing rule walks for the nearest tree with a
// verdict. The first is ref's own.
func Recent(ctx context.Context, dir, ref string, n int) ([]Commit, error) {
	if ref == "" || strings.HasPrefix(ref, "-") || n < 1 {
		return nil, fmt.Errorf("%q is not a ref skein reads", ref)
	}
	r, err := rev(ref)
	if err != nil {
		return nil, err
	}
	v := verb("log", append(words("rev-list", "--first-parent", "--no-commit-header", "--format=%H %T", "--max-count="+strconv.Itoa(n)),
		gitrun.Slot(gitrun.Rev()), gitrun.Word("--"))...)
	v.Objects = true
	out, err := git(ctx, ShortTimeout(), dir, v, r)
	if err != nil {
		return nil, err
	}
	var cs []Commit
	for _, l := range lines(out) {
		if sha, tree, ok := strings.Cut(l, " "); ok {
			cs = append(cs, Commit{SHA: sha, Tree: tree})
		}
	}
	if len(cs) == 0 {
		return nil, fmt.Errorf("%s has no commits to read", ref)
	}
	return cs, nil
}

// CommitTree is the tree of the commit rev names in the clone at dir, read
// only: what skein proven holds a verdict's tree to.
func (DefaultBranch) CommitTree(ctx context.Context, dir, rev string) (string, error) {
	cs, err := Recent(ctx, dir, rev, 1)
	if err != nil {
		return "", err
	}
	return cs[0].Tree, nil
}

// RefAt is the commit the full ref names in clone, such as
// refs/heads/skein/builder-2, and "" when the clone has no such ref.
func RefAt(ctx context.Context, clone, ref string) (string, error) {
	if !strings.HasPrefix(ref, "refs/") {
		return "", fmt.Errorf("%q is not a full ref", ref)
	}
	r, err := rev(ref)
	if err != nil {
		return "", err
	}
	out, err := git(ctx, ShortTimeout(), clone, verb("for-each-ref", gitrun.Word("for-each-ref"), gitrun.Word("--format=%(refname) %(objectname)"), gitrun.Slot(gitrun.Rev())), r)
	if err != nil {
		return "", err
	}
	// for-each-ref matches a pattern by whole components, so a ref below
	// this one is listed too: only the ref itself answers.
	for _, l := range lines(out) {
		if name, at, ok := strings.Cut(l, " "); ok && name == ref {
			return at, nil
		}
	}
	return "", nil
}

// Branch is the commit of name in clone, locally and on origin, each ""
// where it is not there.
func Branch(ctx context.Context, clone, name string) (local, remote string, err error) {
	if local, err = RefAt(ctx, clone, "refs/heads/"+name); err != nil {
		return "", "", err
	}
	remote, err = RefAt(ctx, clone, "refs/remotes/origin/"+name)
	return local, remote, err
}

// Default is the branch origin/HEAD names in clone, as origin/main, and its
// commit; both "" when the clone sets no origin/HEAD.
func Default(ctx context.Context, clone string) (name, at string, err error) {
	return defaultRef(ctx, ShortTimeout(), clone)
}

// defaultRef is Default within limit.
func defaultRef(ctx context.Context, limit time.Duration, clone string) (name, at string, err error) {
	out, err := git(ctx, limit, clone, verb("for-each-ref", words("for-each-ref", "--format=%(symref:short) %(objectname)", "refs/remotes/"+DefaultRef)...))
	if err != nil {
		return "", "", err
	}
	for _, l := range lines(out) {
		if n, a, ok := strings.Cut(l, " "); ok && n != "" && !strings.HasPrefix(n, "-") {
			return n, a, nil
		}
	}
	return "", "", nil
}

// A Worktree is one of a clone's checkouts, as git lists it: its folder and
// the branch it has out, "" for none.
type Worktree struct{ Dir, Branch string }

// Worktrees are clone's checkouts, the main one first, as gitrun's
// Worktrees reads them.
func Worktrees(ctx context.Context, clone string) ([]Worktree, error) {
	ws, err := within(ctx, ShortTimeout(), "worktree", func(ctx context.Context, g *gitrun.Git) ([]gitrun.Worktree, error) {
		return g.Worktrees(ctx, folder(clone))
	})
	if err != nil {
		return nil, err
	}
	out := make([]Worktree, 0, len(ws))
	for _, w := range ws {
		out = append(out, Worktree{Dir: w.Path, Branch: strings.TrimPrefix(w.Branch, "refs/heads/")})
	}
	return out, nil
}

// ParseWorktrees reads `git worktree list --porcelain`.
func ParseWorktrees(out []byte) []Worktree {
	var all []Worktree
	for l := range strings.SplitSeq(string(out), "\n") {
		switch {
		case strings.HasPrefix(l, "worktree "):
			all = append(all, Worktree{Dir: strings.TrimPrefix(l, "worktree ")})
		case strings.HasPrefix(l, "branch ") && len(all) > 0:
			all[len(all)-1].Branch = strings.TrimPrefix(strings.TrimPrefix(l, "branch "), "refs/heads/")
		}
	}
	return all
}

// IncludeFile is the file in a repository's root that names the ignored
// files a new worktree copies from the main clone: Claude's, honoured by
// skein's worktrees too (D26).
const IncludeFile = ".worktreeinclude"

// MaxIncluded is the most files one IncludeFile may name: more is a
// pattern that reaches a build folder, not a file a worktree needs.
const MaxIncluded = 1000

// Included is the files in clone that clone's IncludeFile names and git
// ignores, as Claude reads them: only files that match and are gitignored,
// so a tracked file is never one and a copy leaves git status clean. None
// where there is no IncludeFile.
func Included(ctx context.Context, clone string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(clone, IncludeFile)); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	others := words("ls-files", "-z", "--others", "--ignored")
	named, err := git(ctx, ShortTimeout(), clone, verb("ls-files", append(others, gitrun.Word("--exclude-from="+IncludeFile))...))
	if err != nil {
		return nil, err
	}
	files := nul(named)
	if len(files) == 0 {
		return nil, nil
	}
	if len(files) > MaxIncluded {
		return nil, fmt.Errorf("%s names %d files, more than %d", IncludeFile, len(files), MaxIncluded)
	}
	v := verb("ls-files", append(others, gitrun.Word("--exclude-standard"), gitrun.Word("--"))...)
	vals := make([]gitrun.Value, 0, len(files))
	lit := literal()
	for _, f := range files {
		val, err := lit.Value(f)
		if err != nil {
			return nil, err
		}
		v.Args = append(v.Args, gitrun.Slot(lit))
		vals = append(vals, val)
	}
	ignored, err := git(ctx, ShortTimeout(), clone, v, vals...)
	if err != nil {
		return nil, err
	}
	return nul(ignored), nil
}

// Ignored is what git ignores in the worktree dir, which a remove of the
// worktree deletes with it and git's own check says nothing of: each file,
// and a folder holding nothing else as one name ending in "/".
func Ignored(ctx context.Context, dir string) ([]string, error) {
	args := []string{"ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory", "--no-empty-directory"}
	out, err := read(ctx, ShortTimeout(), dir, args...)
	if err != nil {
		return nil, err
	}
	return nul(out), nil
}

// literal is a new kind of a path ls-files is handed as itself: written with
// git's literal magic, so no * or ? in a file's name is read as a pattern.
func literal() gitrun.Kind {
	return gitrun.NewKind("literal path", func(s string) error {
		if strings.ContainsAny(s, "\n\r") {
			return errors.New("a path git lists holds no line break")
		}
		return nil
	}, func(s string) string { return ":(literal)" + s })
}

// Absent is each of files, relative to dir, that is not there.
func Absent(dir string, files []string) []string {
	var out []string
	for _, f := range files {
		if _, err := os.Lstat(filepath.Join(dir, f)); err != nil {
			out = append(out, f)
		}
	}
	return out
}

// nul is out's NUL-separated fields.
func nul(out []byte) []string {
	var l []string
	for s := range strings.SplitSeq(string(out), "\x00") {
		if s != "" {
			l = append(l, s)
		}
	}
	return l
}
