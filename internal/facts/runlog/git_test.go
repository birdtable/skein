package runlog

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/gitread"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:noctx // a test's own repository
	c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// The run logs are read from the main clone's origin/HEAD: a NOW line on
// the remote's default branch is read, and one committed only locally is
// not (the first design's Identity and resume).
func TestTheRunLogsAreTheRemotesDefaultBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	data := t.TempDir()
	g := Git{Clone: filepath.Join(data, "clone"), Repo: "acme/hq", Dir: "docs/runs", Remote: gitread.DefaultBranch{}}
	root := t.TempDir()
	origin, seed := filepath.Join(root, "origin.git"), filepath.Join(root, "seed")
	git(t, root, "init", "-q", "--bare", "-b", "main", origin)
	git(t, root, "clone", "-q", origin, seed)
	_ = os.MkdirAll(filepath.Join(seed, "docs", "runs"), 0o700)
	_ = os.WriteFile(filepath.Join(seed, "docs", "runs", "2026-10-21.md"), []byte("NOW (hub): hq#12\n"), 0o600)
	_ = os.WriteFile(filepath.Join(seed, "docs", "runs", "notes.txt"), []byte("NOW (hub): not a log\n"), 0o600)
	git(t, seed, "add", ".")
	git(t, seed, "commit", "-q", "-m", "a")
	git(t, seed, "push", "-q", "origin", "main")
	_ = os.MkdirAll(filepath.Dir(g.Clone), 0o700)
	git(t, root, "clone", "-q", origin, g.Clone)
	_ = os.WriteFile(filepath.Join(g.Clone, "docs", "runs", "2026-10-22.md"), []byte("NOW (hub): only local\n"), 0o600)
	git(t, g.Clone, "add", ".")
	git(t, g.Clone, "commit", "-q", "-m", "local")

	files, err := g.Files(context.Background())
	if err != nil || !slices.Equal(files, []string{"docs/runs/2026-10-21.md"}) {
		t.Fatalf("%v %v", files, err)
	}
	l, ok, err := Now(context.Background(), g, files, "hub")
	if err != nil || !ok || l.Text != "NOW (hub): hq#12" || g.Where() != "acme/hq on its default branch" {
		t.Errorf("%+v %v %v", l, ok, err)
	}
	if _, err := (Git{Clone: t.TempDir(), Dir: "docs/runs", Remote: gitread.DefaultBranch{}}).Files(context.Background()); err == nil {
		t.Error("a folder that is no clone")
	}
}

// B-524: the clone the run logs are read from is fetched before it is read,
// so a log another agent pushed since the clone was made is listed; a fetch
// that fails reads the last fetched ref and says so, since a stale run log
// can't grant work; and a clone fetched within FetchEvery is not fetched
// again, so agents booting together make one fetch.
//
// What it costs when this fails: an agent's brief shows a NOW line, or a
// run log, days old because no one fetched the clone but the brief; or, when
// the machine is loaded and a fetch fails, every brief at a restart has no
// run log; or twenty agents booting at once make twenty fetches.
func TestTheRunLogsCloneIsFetchedBeforeItIsRead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "clone")
	git(t, root, "init", "-q", "--bare", "-b", "main", origin)
	git(t, root, "clone", "-q", origin, seed)
	_ = os.MkdirAll(filepath.Join(seed, "docs", "runs", "build"), 0o700)
	write := func(name string) {
		_ = os.WriteFile(filepath.Join(seed, "docs", "runs", "build", name), []byte("NOW (hub): "+name+"\n"), 0o600)
		git(t, seed, "add", ".")
		git(t, seed, "commit", "-q", "-m", name)
		git(t, seed, "push", "-q", "origin", "main")
	}
	write("2026-10-21.md")
	git(t, root, "clone", "-q", origin, clone)
	write("2026-10-22.md")
	old := time.Now().Add(-time.Hour)
	fetchHead := filepath.Join(clone, ".git", "FETCH_HEAD")
	_ = os.WriteFile(fetchHead, nil, 0o600)
	_ = os.Chtimes(fetchHead, old, old)

	g := Git{Clone: clone, Dir: "docs/runs", Remote: gitread.DefaultBranch{}}
	files, err := g.Files(context.Background())
	if want := []string{"docs/runs/build/2026-10-21.md", "docs/runs/build/2026-10-22.md"}; err != nil || !slices.Equal(files, want) {
		t.Fatalf("got %v %v, want %v", files, err, want)
	}

	// Within FetchEvery it does not fetch again: a log pushed now is not
	// listed until the minute is up.
	write("2026-10-23.md")
	if files, err := g.Files(context.Background()); err != nil || len(files) != 2 {
		t.Errorf("a second read within the minute fetched: %v %v", files, err)
	}

	// A failed fetch lists what the last one got, and says so.
	_ = os.Chtimes(fetchHead, old, old)
	git(t, clone, "remote", "set-url", "origin", filepath.Join(root, "gone.git"))
	files, err = g.Files(context.Background())
	st, ok := StaleOf(err)
	if len(files) != 2 || !ok || !strings.Contains(st.Error(), "run log as of "+old.UTC().Format("2006-01-02 15:04Z")+"; the fetch just failed") {
		t.Errorf("a failed fetch: %v %v", files, err)
	}

	// A clone with no ref at all is an error.
	if _, err := (Git{Clone: t.TempDir(), Dir: "docs/runs", Remote: gitread.DefaultBranch{}}).Files(context.Background()); err == nil {
		t.Error("a folder that is no clone")
	}
}
