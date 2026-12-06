package acceptance

import (
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// proofBench is a throwaway project repo with the real Taskfile in it,
// and a run-log repo on the machine where the real skein proven reads it. Nothing in it is the
// machine's own. The push tier is read as hatch hook hands it a push, through task --dry: the
// pushed refs in HATCH_HOOK_REFS and whether main is among them in HATCH_HOOK_FULL (#3450 B1).
type proofBench struct {
	t           *testing.T
	repo, fleet string // the project's repo; the run logs' main clone
	seed        string // where the run log is written before it is pushed
	root, task  string // this clone, which holds the tools and the gate helper; go-task
	env         []string
	today       string
}

func newProofBench(t *testing.T) *proofBench {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	root := t.TempDir()
	machine := map[string]string{
		"XDG_CONFIG_HOME": t.TempDir(), "XDG_STATE_HOME": t.TempDir(), "XDG_DATA_HOME": t.TempDir(),
		"CLAUDE_CONFIG_DIR": clitest.SignedIn(t, t.TempDir()),
	}
	bin := filepath.Join(root, "bin")
	clone, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	b := &proofBench{t: t, repo: filepath.Join(root, "repo"), seed: filepath.Join(root, "seed"), root: clone,
		fleet: filepath.Join(machine["XDG_DATA_HOME"], "skein", "tidy", "repos", "me", "fleet"), today: time.Now().UTC().Format("2006-01-02")}
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	skeinBin := clitest.Binary(t)
	env := testkit.Clean(os.Environ())
	for k, v := range machine {
		env = append(env, k+"="+v)
	}
	b.env = append(testkit.Clean(os.Environ()), env...)
	b.env = append(b.env, "SKEIN_BIN="+skeinBin, "PATH="+bin+":"+filepath.Dir(mustLook(t, "git"))+":"+filepath.Dir(mustLook(t, "go"))+":/usr/bin:/bin",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")

	// the run logs: a bare origin, a seed that writes to it, the machine's clone of it
	origin := filepath.Join(root, "fleet.git")
	b.git(root, "init", "-q", "--bare", "-b", "main", origin)
	b.git(root, "clone", "-q", origin, b.seed)
	b.write(filepath.Join(b.seed, "docs", "runs", b.today+".md"), "NOW (e2e): nothing yet\n", 0o600)
	b.git(b.seed, "add", "-A")
	b.git(b.seed, "commit", "-q", "-m", "a run log")
	b.git(b.seed, "push", "-q", "origin", "main")
	if err := os.MkdirAll(filepath.Dir(b.fleet), 0o750); err != nil {
		t.Fatal(err)
	}
	b.git(root, "clone", "-q", origin, b.fleet)

	// the project: a roster that names the run logs and an e2e, and the real Taskfile
	b.git(root, "init", "-q", "-b", "main", b.repo)
	b.write(filepath.Join(b.repo, "skein.toml"), "project = \"tidy\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[runs]\nrepo = \"me/fleet\"\n\n[agents]\ne2e = { kind = \"e2e\", repo = \"me/tidy\" }\n", 0o600)
	for _, f := range []string{"Taskfile.yml"} {
		body, err := os.ReadFile(filepath.Join(clone, f))
		if err != nil {
			t.Fatal(err)
		}
		b.write(filepath.Join(b.repo, f), string(body), 0o755)
	}
	c := exec.CommandContext(t.Context(), "go", "-C", clone, "tool", "-n", "-modfile=tools/task.mod", "task") //nolint:gosec // go, asked for the go-task this clone pins
	c.Env = b.env
	out, err := c.Output()
	if err != nil {
		t.Fatalf("go tool -n task: %v", err)
	}
	// the bench runs its own copy: the one go tool -n names is in the shared build cache, which
	// other checkouts' builds write, and an exec of it then fails "text file busy" (#3816)
	cached := strings.TrimSpace(string(out))
	body, err := os.ReadFile(cached)
	if err != nil {
		t.Fatal(err)
	}
	b.task = filepath.Join(bin, filepath.Base(cached))
	isolate.WriteProgram(t, b.task, body, 0o700)
	return b
}

func mustLook(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skip("no " + name)
	}
	return p
}

func (b *proofBench) write(path, body string, mode os.FileMode) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		b.t.Fatal(err)
	}
}

func (b *proofBench) git(dir string, args ...string) string {
	b.t.Helper()
	c := exec.Command("git", args...)
	c.Dir, c.Env = dir, b.env
	out, err := c.CombinedOutput()
	if err != nil {
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit adds a file named for the tree it makes and returns the commit's tree.
func (b *proofBench) commit(name string) (tree string) {
	b.t.Helper()
	b.write(filepath.Join(b.repo, name), name+"\n", 0o600)
	b.git(b.repo, "add", "-A")
	b.git(b.repo, "commit", "-q", "-m", name)
	return b.git(b.repo, "rev-parse", "HEAD^{tree}")
}

// log adds lines to today's run log on the fleet's origin, and fetches the machine's clone.
func (b *proofBench) log(lines ...string) {
	b.t.Helper()
	path := filepath.Join(b.seed, "docs", "runs", b.today+".md")
	old, _ := os.ReadFile(path) //nolint:errcheck // the seed wrote it
	b.write(path, string(old)+strings.Join(lines, "\n")+"\n", 0o600)
	b.git(b.seed, "commit", "-q", "-am", "a verdict")
	b.git(b.seed, "push", "-q", "origin", "main")
	b.git(b.fleet, "fetch", "-q", "origin")
}

// push is what the push tier makes of a push of ref, as hatch hook hands it over: proven where
// the real skein proven names HEAD's tree, full where the push is full and nothing proved it,
// branch elsewhere. It reads the status line of a full member, register-placeholder, under
// task --dry, which runs only the Taskfile's own reading of the push.
func (b *proofBench) push(ref string) string {
	b.t.Helper()
	full := "0"
	if ref == "refs/heads/main" {
		full = "1"
	}
	sha := b.git(b.repo, "rev-parse", "HEAD")
	c := exec.CommandContext(b.t.Context(), b.task, "--dry", "--verbose", "register-placeholder", "ROOT="+b.root, "OUT="+b.t.TempDir()) //nolint:gosec // the go-task this clone pins, as go tool -n named it
	c.Dir, c.Env = b.repo, append(slices.Clone(b.env), "HATCH_HOOK_FULL="+full,
		"HATCH_HOOK_REFS="+sha+":0000000000000000000000000000000000000000:"+hex.EncodeToString([]byte(ref)))
	o, err := c.CombinedOutput()
	if err != nil {
		b.t.Fatalf("task --dry register-placeholder: %v\n%s", err, o)
	}
	out := string(o)
	if _, after, ok := strings.Cut(out, "skip register-placeholder "); ok {
		if f := strings.Fields(after); len(f) >= 2 {
			return f[1]
		}
	}
	b.t.Fatalf("no status line for register-placeholder:\n%s", out)
	return ""
}

// R9, G-633. A full push skips the full members for a tree a Go-tier proof names, through the real
// skein proven reading a real run log, and a tree with no proof line, or a proof a later failed
// line takes back, or a run log it cannot read, gets the full check. The release's own gate, the
// release task's Linux proof of this very tree, is the gate's TestReleaseTakesTheLinuxProofOfTheGoTiers.
//
// What it costs when this fails: a push to main or a release goes out on a tree nobody checked,
// because a missing or failed proof was read as proven.
func TestAMissingOrFailedProofIsNeverReadAsProven(t *testing.T) {
	t.Parallel()
	b := newProofBench(t)
	proof := func(tree, subject string) string {
		return "E2E (e2e): proven " + subject + " at " + b.git(b.repo, "rev-parse", "--short", "HEAD") + " — tree " + tree + ": make verify, 12 journeys"
	}

	// a tree with a proof line skips the full members on main
	proved := b.commit("proved")
	b.log(proof(proved, "tidy#1"))
	if got := b.push("refs/heads/main"); got != "proven" {
		t.Errorf("a proven tree pushed to main: %s, want proven", got)
	}

	// the same repo with the proof line removed: the tree is checked in full
	b.commit("bare")
	if got := b.push("refs/heads/main"); got != "full" {
		t.Errorf("a tree with no proof line: %s, want full", got)
	}

	// a proof taken back by a later failed line is checked in full too
	failed := b.commit("failed")
	b.log(proof(failed, "tidy#2"), "E2E (e2e): failed tidy#2 at "+b.git(b.repo, "rev-parse", "--short", "HEAD")+" — tree "+failed+": the journeys broke")
	if got := b.push("refs/heads/main"); got != "full" {
		t.Errorf("a proof a later failed line took back: %s, want full", got)
	}

	// a run log skein cannot read is not a proof: the clone is gone, and a v* tag is full (RB2)
	if err := os.RemoveAll(b.fleet); err != nil {
		t.Fatal(err)
	}
	if got := b.push("refs/tags/v0.0.1"); got != "full" {
		t.Errorf("a run log that cannot be read, for a v* tag: %s, want full", got)
	}

}
