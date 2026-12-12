package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// DoctorLocks are the git locks in the roster's repositories that a stopped
// git left: an empty index.lock or ref lock nobody holds, which
// every later checkout, commit or fetch there refuses over until a person
// moves it aside. doctor names each, with the line that moves it, and moves
// none (R1).
type DoctorLocks struct {
	// Repos are the repositories read: each agent's folder, the main clones
	// and the run logs' clones, one each however many worktrees share it.
	Repos  int          `json:"repos"`
	Stale  []DoctorLock `json:"stale"`
	Unread []string     `json:"unread,omitempty"`
}

// DoctorLock is one stale lock: where, written when, and the line that
// moves it aside.
type DoctorLock struct {
	Path  string    `json:"path"`
	Since time.Time `json:"since"`
	Move  string    `json:"move"`
}

// StaleLock is how old a lock is before doctor names it: git holds one for
// the length of a command, and a fetch on a loaded machine takes a minute.
const StaleLock = 5 * time.Minute

// readProcs is the process table. A seam for the tests.
var readProcs = proc.ReadTable

// lockDirs are the folders of the roster at file whose repositories are
// read for locks: every agent's, its repo's main clone, and the clones the
// run logs and the phase are read from. A roster that does not load is
// none: placeRoster says why.
func lockDirs(folders paths.Dirs, file string) []string {
	f := rosterAt(folders, file)
	if f == nil {
		return nil
	}
	var dirs []string
	for _, a := range f.Agents {
		if d, err := f.AgentDir(folders, a); err == nil {
			dirs = append(dirs, d)
		}
	}
	return append(dirs, cloneDirs(folders, f)...)
}

// rosterAt is the roster at file under folders, nil when there is none or it does not load.
func rosterAt(folders paths.Dirs, file string) *formation.Formation {
	if _, err := os.Stat(file); file == "" || err != nil {
		return nil
	}
	mp, err := machine.ConfigPath(folders)
	if err != nil {
		return nil
	}
	t, err := config.Load(config.Paths{Roster: file, Machine: mp, Dirs: folders})
	if err != nil {
		return nil
	}
	return t.Formation
}

// cloneDirs are f's main clones: each agent's repo, the run logs' and the
// phase's, in the order lockDirs takes them.
func cloneDirs(folders paths.Dirs, f *formation.Formation) []string {
	var dirs []string
	clone := func(repo string) {
		if d, err := f.CloneDir(folders, repo); err == nil {
			dirs = append(dirs, d)
		}
	}
	for _, a := range f.Agents {
		if a.Repo != "" {
			clone(a.Repo)
		}
	}
	for _, l := range f.RunLogs() {
		clone(l.Repo)
	}
	if f.Phase != nil {
		clone(f.Phase.Repo)
	}
	return dirs
}

// fetchFailures are the clones of the roster at file whose last fetch failed,
// each as a line that names the clone, since when, why, and any lock
// it stopped on. skein removes none: that is a person's.
func fetchFailures(folders paths.Dirs, file string) []string {
	f := rosterAt(folders, file)
	if f == nil {
		return nil
	}
	return fetchFailuresOf(cloneDirs(folders, f))
}

// bareWarnings are the clones of the roster at file that have a work tree
// and core.bare=true, each as the line that names it and its repair. The
// watch repairs one itself under --apply; doctor changes none (R1).
func bareWarnings(ctx context.Context, folders paths.Dirs, file string) []string {
	f := rosterAt(folders, file)
	if f == nil {
		return nil
	}
	return bareLines(ctx, cloneDirs(folders, f))
}

func fetchFailuresOf(clones []string) []string {
	var out []string
	var seen []string
	for _, c := range clones {
		if slices.Contains(seen, c) {
			continue
		}
		seen = append(seen, c)
		if ff, ok := gitread.ReadFetchFailure(c); ok {
			out = append(out, ff.Line(c))
		}
	}
	return out
}

// readLocks is the stale locks in the repositories of dirs. A lock is stale
// when it is StaleLock old and no git runs that started before it was last
// written: a git that started later cannot be the one holding it. A git
// whose start the table can't say is counted as one that could, so a lock
// is named only when it is plainly left (R9).
func readLocks(ctx context.Context, now time.Time, dirs []string) DoctorLocks {
	r := DoctorLocks{Stale: []DoctorLock{}}
	commons := commonDirs(ctx, dirs, &r)
	r.Repos = len(commons)
	var old []gitread.Lock
	common := map[string]string{} // lock path to its repository's common folder
	for _, c := range commons {
		locks, err := gitread.Locks(c)
		if err != nil {
			r.Unread = append(r.Unread, c+": "+err.Error())
			continue
		}
		for _, l := range locks {
			if now.Sub(l.Mod) >= StaleLock {
				old = append(old, l)
				common[l.Path] = c
			}
		}
	}
	if len(old) == 0 {
		return r
	}
	t, err := readProcs()
	if err != nil {
		r.Unread = append(r.Unread, "the process table: "+err.Error())
		return r
	}
	var gits []proc.Proc
	for _, p := range t {
		if p.Name == "git" {
			gits = append(gits, p)
		}
	}
	for _, l := range old {
		if slices.ContainsFunc(gits, func(p proc.Proc) bool { return couldHold(p, l.Mod) }) {
			continue
		}
		r.Stale = append(r.Stale, DoctorLock{Path: l.Path, Since: l.Mod, Move: moveLine(common[l.Path], l.Path)})
	}
	slices.SortFunc(r.Stale, func(a, b DoctorLock) int { return a.Since.Compare(b.Since) })
	return r
}

// StaleLocks is the folder in a repository's common folder that doctor's line
// moves a lock under refs/ to.
const StaleLocks = "skein-stale-locks"

// moveLine is the line that moves the lock at path aside. A lock outside
// refs/ takes a .stale beside it. One under refs/ cannot: git reads
// HEAD.lock.stale there as a ref and every fetch fails, so it goes to
// StaleLocks in common, out of the ref tree, still ending in .stale so
// the next read does not take it for a lock; pasteLine says it in words when it cannot be a line.
func moveLine(common, path string) string {
	rel, err := filepath.Rel(common, path)
	if err != nil || common == "" || !slices.Contains(strings.Split(filepath.ToSlash(rel), "/"), "refs") {
		return pasteLine(fmt.Sprintf("move %q aside to %q (no line to paste: the path holds what a shell cannot carry)", path, path+".stale"), []string{"mv", path, path + ".stale"})
	}
	dest := filepath.Join(common, StaleLocks, rel+".stale")
	return pasteLine(fmt.Sprintf("move %q to %q (no line to paste: the path holds what a shell cannot carry)", path, dest), []string{"mkdir", "-p", filepath.Dir(dest)}, []string{"mv", path, dest})
}

// commonDirs are the repositories of dirs, each once however many of its
// worktrees dirs name. A folder that is not there, or not a repository yet,
// is not read and not unread; one git can't read is unread in r.
func commonDirs(ctx context.Context, dirs []string, r *DoctorLocks) []string {
	var commons []string
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, ".git")); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		c, err := gitread.CommonDir(ctx, d)
		if err != nil {
			r.Unread = append(r.Unread, d+": "+err.Error())
			continue
		}
		if !slices.Contains(commons, c) {
			commons = append(commons, c)
		}
	}
	return commons
}

// couldHold is whether git p could hold a lock last written at mod: it
// started no later, to the second ps says a start in, or it is a start the
// table can't say.
func couldHold(p proc.Proc, mod time.Time) bool {
	start, ok := proc.When(p.Start)
	return !ok || !start.After(mod)
}

// lockWarnings are r's stale locks as doctor's warnings.
func lockWarnings(r DoctorLocks) []string {
	var w []string
	for _, l := range r.Stale {
		w = append(w, fmt.Sprintf("%s was left by a git that stopped (written %s, and no git running holds it), and every git that needs it there refuses: %s moves it aside",
			l.Path, l.Since.Local().Format("2006-01-02 15:04"), l.Move))
	}
	return w
}

func printLocks(r DoctorLocks) {
	if r.Repos == 0 && len(r.Unread) == 0 {
		return
	}
	stale := con.Good("none stale")
	if n := len(r.Stale); n > 0 {
		stale = con.Attn(fmt.Sprintf("%d stale", n))
	}
	con.Log("%s %s, %s", con.Column("git locks", 14), plural(r.Repos, "repository", "repositories"), stale)
}
