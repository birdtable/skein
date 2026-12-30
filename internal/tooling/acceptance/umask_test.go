package acceptance

import (
	"io/fs"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/skein/internal/adapters/disk"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The binary, started under umask 0002 as a Debian login starts it, makes no
// clone, worktree or folder that its group or others can write. Every command
// runs under that umask, so the Engine that init starts has it too.
//
// What it costs when this fails: a check that trusts only a folder its account
// alone can write refuses every worktree skein made.
func TestWhatSkeinMakesUnderAGroupUmaskIsNotGroupWritable(t *testing.T) {
	t.Parallel()
	dir, env, _ := unkeptFleetMachine(t)
	bin := clitest.Binary(t)
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		sh := append([]string{"-c", `umask 0002; exec "$0" "$@"`, bin}, args...)
		if r := clitest.RunAt(t, shell, dir, env, sh...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	remote := filepath.ToSlash(isolate.TempDir(t)) + "/"
	repo := filepath.Join(remote, "me", "acme")
	gittest.Init(t, repo)
	gittest.Write(t, repo, map[string]string{filepath.ToSlash(filepath.Join("made", "by", "git.txt")): "one\n"})
	gittest.Commit(t, repo, "one file in folders")
	// Before the first run, which gives the case's home a config of its own
	// where it has none.
	gittest.Rewrite(t, clitest.Home(t), remote, "https://github.com/")

	run("fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply")
	run("fleet", "init", "--apply")
	run("fleet", "start", "--apply")

	checkedOut := 0
	d := clitest.Dirs(t, env)
	for _, root := range []string{d.Data, d.State} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			// Folders and plain files: a link's bits say nothing, and a
			// socket is the Engine's door.
			if err != nil || !d.IsDir() && !d.Type().IsRegular() {
				return err
			}
			if d.Name() == "git.txt" {
				checkedOut++
			}
			open, _, err := disk.Disk{}.SharedWrite(path)
			if err == nil && open {
				t.Errorf("%s: its group or others can write it", path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checkedOut == 0 {
		t.Fatal("no clone or worktree holds the repo's file, so nothing git made was checked")
	}
}
