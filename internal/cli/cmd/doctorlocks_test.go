package cmd

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
)

// #179: doctor names a git lock left by a git that stopped, older
// than StaleLock and written after every git running started, with the line
// that moves it aside, and moves nothing. A fresh lock, and one a git that
// started before it could hold, are not named; a table it can't read is
// unread, never no git.
//
// What it costs when this fails: an empty index.lock blocks every checkout
// in a worktree until someone thinks to look, as e2e's did for a day and the
// hub's main clone's for eight hours; or doctor names a lock a running git
// holds, and the person who moves it breaks that git's write.
func TestDoctorNamesTheGitLocksAStoppedGitLeft(t *testing.T) {
	p := newProject(t, strings.Replace(twoAgents, "cap = %d\n", "cap = 2\n", 1))
	hub, builder := p.worktree(t, "hub"), p.worktree(t, "builder")
	now := time.Now()
	plant := func(path string, age time.Duration) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	left := filepath.Join(hub, ".git", "index.lock")
	plant(left, time.Hour)
	left, _ = filepath.EvalSymlinks(left) // git names the folder as it resolves
	plant(filepath.Join(builder, ".git", "refs", "heads", "main.lock"), time.Minute)
	gitAt := func(age time.Duration) proc.Table {
		return proc.Table{7: {PID: 7, Name: "git", Start: now.Add(-age).UTC().Format("Mon Jan 2 15:04:05 2006")},
			8: {PID: 8, Name: "zsh", Start: now.Add(-3 * time.Hour).UTC().Format("Mon Jan 2 15:04:05 2006")}}
	}

	swap(t, &readProcs, func() (proc.Table, error) { return gitAt(30 * time.Minute), nil })
	r := ReadDoctor(context.Background(), func() time.Time { return now }, p.file)
	if r.Locks.Repos != 2 || len(r.Locks.Stale) != 1 || r.Locks.Stale[0].Path != left {
		t.Fatalf("locks %+v", r.Locks)
	}
	if m := r.Locks.Stale[0].Move; m != argvLine([]string{"mv", left, left + ".stale"}) {
		t.Errorf("move line %q", m)
	}
	if w := strings.Join(r.Warnings, "\n"); !strings.Contains(w, left+" was left by a git that stopped") || strings.Contains(w, "main.lock") {
		t.Errorf("warnings:\n%s", w)
	}
	if _, err := os.Stat(left); err != nil {
		t.Errorf("doctor moved the lock: %v", err)
	}

	swap(t, &readProcs, func() (proc.Table, error) { return gitAt(2 * time.Hour), nil })
	if r := ReadDoctor(context.Background(), func() time.Time { return now }, p.file); len(r.Locks.Stale) != 0 {
		t.Errorf("a lock a running git could hold was named: %+v", r.Locks)
	}

	swap(t, &readProcs, func() (proc.Table, error) { return nil, errors.New("ps: no") })
	r = ReadDoctor(context.Background(), func() time.Time { return now }, p.file)
	if len(r.Locks.Stale) != 0 || !strings.Contains(strings.Join(r.Unread, "\n"), "the git locks: the process table: ps: no") {
		t.Errorf("an unread table: locks %+v, unread %v", r.Locks, r.Unread)
	}
}

// #334: a clone whose fetch failed is named by doctor with the lock it
// stopped on, and the lock stays where it is for a person to remove.
//
// What it costs when this fails: a project's clone stops syncing, its roster
// and phase run days old, and doctor says the machine is well.
func TestDoctorNamesAClonesFailedFetchAndLeavesItsLock(t *testing.T) {
	p := newProject(t, strings.Replace(twoAgents, "cap = %d\n", "cap = 2\n", 1))
	clone := filepath.Join(p.home, "repos", "me", "acme")
	lock := filepath.Join(clone, ".git", "refs", "remotes", "origin", "main.lock")
	_ = os.MkdirAll(filepath.Dir(lock), 0o700)
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := ReadDoctor(context.Background(), time.Now, p.file)
	if w := strings.Join(r.Warnings, "\n"); strings.Contains(w, "has not fetched") {
		t.Fatalf("a clone that never failed a fetch is named:\n%s", w)
	}
	gitread.RecordFetch(clone, errors.New("git fetch: error: cannot lock ref 'refs/remotes/origin/main': Unable to create '"+lock+"': File exists."), time.Now())
	r = ReadDoctor(context.Background(), time.Now, p.file)
	w := strings.Join(r.Warnings, "\n")
	if !strings.Contains(w, clone+" has not fetched since") || !strings.Contains(w, lock+" is a lock skein did not take") {
		t.Errorf("doctor does not name the clone and its lock:\n%s", w)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Errorf("doctor removed the lock: %v", err)
	}
	if rep, _ := ReadStatus(context.Background(), envDirs(t), p.file); len(rep.Sync) != 1 || !strings.Contains(rep.Sync[0], lock) {
		t.Errorf("status does not carry the failed fetch: %v", rep.Sync)
	}
	if got := fetchFailures(envDirs(t), p.file); len(got) != 1 {
		t.Errorf("a clone both agents share is named %d times: %v", len(got), got)
	}
}

// doctor's line for a stale lock under refs/ moves it out of the ref
// tree. Following the old advice left refs/remotes/origin/HEAD.lock.stale,
// which git reads as a ref, and every fetch failed.
//
// What it costs when this fails: the person who follows doctor's advice
// turns one stuck fetch into a clone no fetch works in.
func TestDoctorMovesARefLockOutOfTheRefTree(t *testing.T) {
	p := newProject(t, strings.Replace(twoAgents, "cap = %d\n", "cap = 2\n", 1))
	hub := p.worktree(t, "hub")
	now := time.Now()
	lock := filepath.Join(hub, ".git", "refs", "remotes", "origin", "HEAD.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	swap(t, &readProcs, func() (proc.Table, error) { return proc.Table{}, nil })
	r := ReadDoctor(context.Background(), func() time.Time { return now }, p.file)
	if len(r.Locks.Stale) != 1 {
		t.Fatalf("locks %+v", r.Locks)
	}
	move := r.Locks.Stale[0].Move
	if strings.Contains(move, "HEAD.lock.stale") && !strings.Contains(move, StaleLocks) {
		t.Fatalf("the line leaves the lock inside refs/: %s", move)
	}
	out, err := exec.Command("sh", "-c", move).CombinedOutput() //nolint:gosec // doctor's own line, in a temp repository
	if err != nil {
		t.Fatalf("%s: %v\n%s", move, err, out)
	}
	if _, err := os.Stat(lock); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the lock is still there: %v", err)
	}
	git := func(args ...string) string {
		c := exec.Command("git", append([]string{"-C", hub}, args...)...) //nolint:gosec // fixed arguments
		c.Env = testkit.Clean(os.Environ())
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("for-each-ref") // git reads every ref: a stray one fails here
	if r := ReadDoctor(context.Background(), func() time.Time { return now }, p.file); len(r.Locks.Stale) != 0 {
		t.Errorf("the moved lock is named again: %+v", r.Locks)
	}
}
