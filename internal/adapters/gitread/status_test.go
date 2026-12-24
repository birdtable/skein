package gitread

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// filtered is a repository with one commit of a.txt, which .gitattributes
// gives filter x, and a.txt changed since, so git status cleans it; the
// clean program x would run leaves a mark.
func filtered(t *testing.T) (dir, program, mark string) {
	t.Helper()
	root := t.TempDir()
	dir = filepath.Join(root, "wt")
	// with forward slashes: git's sh runs the program and reads the mark's
	// path, and a config file reads a backslash as an escape
	mark = filepath.ToSlash(filepath.Join(root, "mark"))
	program = filepath.ToSlash(filepath.Join(root, "clean.sh"))
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran >>"+mark+"\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "init", "-q", "-b", "main", dir)
	_ = os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("*.txt filter=x\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o600)
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "a")
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("b\n"), 0o600)
	return dir, program, mark
}

// noGit is whether this machine has no git on its PATH, which the test logs
// and then holds nothing more: a control that records, never a skip.
func noGit(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Logf("no git on this machine (%v): nothing here to read", err)
		return true
	}
	return false
}

// git status runs the clean filter of the driver an attribute
// names, and the worktree's own configuration chooses both, so no -c pins it
// away. Read refuses a filter.<driver>.clean or .process defined in the
// local configuration, in config.worktree, or in a file include.path names,
// naming the key: the tree is not read, never clean, nothing runs, and the
// index's bytes are as they were. The control is plain git on the same
// worktree, which runs the program.
//
// What it costs when this fails: an agent that sets a filter in its worktree
// has the watch or a stop run its program as the operator, around every
// guard skein puts on it.
func TestAReadRefusesAFilterTheWorktreeDefines(t *testing.T) {
	t.Parallel()
	if noGit(t) {
		return
	}
	plant := map[string]func(t *testing.T, dir, program string){
		"local": func(t *testing.T, dir, program string) {
			t.Helper()
			gitIn(t, dir, "config", "filter.x.clean", program)
		},
		"worktree": func(t *testing.T, dir, program string) {
			t.Helper()
			gitIn(t, dir, "config", "extensions.worktreeConfig", "true")
			gitIn(t, dir, "config", "--worktree", "filter.x.clean", program)
		},
		"include": func(t *testing.T, dir, program string) {
			t.Helper()
			inc := filepath.Join(filepath.Dir(dir), "included")
			if err := os.WriteFile(inc, []byte("[filter \"x\"]\n\tclean = "+program+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitIn(t, dir, "config", "include.path", inc)
		},
		"process": func(t *testing.T, dir, program string) {
			t.Helper()
			gitIn(t, dir, "config", "filter.x.process", program)
		},
	}
	for name, set := range plant {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, program, mark := filtered(t)
			set(t, dir, program)
			if name == "local" {
				ctl := exec.CommandContext(t.Context(), "git", "-C", dir, "status", "--porcelain") //nolint:gosec // the control: plain git on the test's own worktree
				ctl.Env = testkit.Clean(os.Environ())
				if out, err := ctl.CombinedOutput(); err != nil {
					t.Fatalf("control: %v\n%s", err, out)
				}
				if _, err := os.Stat(mark); err != nil {
					t.Fatal("control: plain git status ran no clean filter, so the test proves nothing")
				}
				_ = os.Remove(mark)
			}
			index := filepath.Join(dir, ".git", "index")
			before, _ := os.ReadFile(index)
			st, err := Read(context.Background(), dir)
			if err == nil || !strings.Contains(err.Error(), "filter.x.") || st.Dirty != nil {
				t.Errorf("a planted filter: %+v %v", st, err)
			}
			if b, err := os.ReadFile(mark); err == nil {
				t.Errorf("the read ran the filter:\n%s", b)
			}
			if after, _ := os.ReadFile(index); !bytes.Equal(before, after) {
				t.Error("the read rewrote the index")
			}
		})
	}
}

// An attribute that names a driver no configuration defines runs nothing,
// so the worktree reads as any other: dirty, with its path.
//
// What it costs when this fails: every repository that names a filter only
// its own CI defines (lfs, say) reads as unread, and R3 refuses its stops.
func TestAnUndefinedFilterReadsAsNormal(t *testing.T) {
	t.Parallel()
	if noGit(t) {
		return
	}
	dir, _, _ := filtered(t)
	st, err := Read(context.Background(), dir)
	if err != nil || st.Dirty == nil || *st.Dirty != 1 || strings.Join(st.Paths, "|") != "a.txt" || st.Branch != "main" || st.Unpushed == nil || *st.Unpushed != 1 {
		t.Errorf("%+v %v", st, err)
	}
}

// The dirty paths are kept up to MaxPaths, and the count is every one, so a
// refused stop names some and counts all.
//
// What it costs when this fails: a stop over a tree with hundreds of new
// files names them all, or counts only what it names.
func TestTheDirtyPathsAreKeptUpToMaxPaths(t *testing.T) {
	t.Parallel()
	if noGit(t) {
		return
	}
	dir := filepath.Join(t.TempDir(), "wt")
	gitIn(t, filepath.Dir(dir), "init", "-q", "-b", "main", dir)
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "a")
	for i := range MaxPaths + 3 {
		_ = os.WriteFile(filepath.Join(dir, "f"+strconv.Itoa(i)), nil, 0o600)
	}
	st, err := Read(context.Background(), dir)
	if err != nil || st.Dirty == nil || *st.Dirty != MaxPaths+3 || len(st.Paths) != MaxPaths {
		t.Errorf("%+v %v", st, err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "b")
	if st, err = Read(context.Background(), dir); err != nil || st.Dirty == nil || *st.Dirty != 0 || st.Paths != nil {
		t.Errorf("a clean tree: %+v %v", st, err)
	}
}
