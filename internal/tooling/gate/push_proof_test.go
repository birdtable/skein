package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// proofBench is a throwaway project repo with the real Taskfile in it,
// and a run-log repo on the machine where the real skein proven reads it. Nothing in it is the
// machine's own. It is the gate's test, not the acceptance suite's: go test's limit for a changed test
// counts its package's compile and TestMain, which there builds skein-engine. The push tier is read as
// hatch hook hands it a push, through task --dry: the pushed refs in HATCH_HOOK_REFS and whether main
// is among them in HATCH_HOOK_FULL.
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
	tmp := isolate.TempDir(t)
	// one variable may name several folders, and then they are one folder
	vars, machine := isolate.FolderVars(), map[string]string{"CLAUDE_CONFIG_DIR": isolate.TempDir(t)}
	for _, name := range []string{vars.Config, vars.State, vars.Data} {
		machine[name] = isolate.TempDir(t)
	}
	signedIn := filepath.Join(machine["CLAUDE_CONFIG_DIR"], ".claude.json")
	if err := os.WriteFile(signedIn, []byte(`{"oauthAccount": {"emailAddress": "ops@example.com"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(tmp, "bin")
	b := &proofBench{t: t, repo: filepath.Join(tmp, "repo"), seed: filepath.Join(tmp, "seed"), root: root(t), task: taskBin(t),
		fleet: filepath.Join(machine[vars.Data], "skein", "tidy", "repos", "me", "fleet"), today: time.Now().UTC().Format("2006-01-02")}
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	skeinBin := testkit.Build("./cmd/skein").Path()
	if skeinBin == "" {
		t.Fatal("go build skein failed")
	}
	env := testkit.Clean(os.Environ())
	for k, v := range machine {
		env = append(env, k+"="+v)
	}
	b.env = append(testkit.Clean(os.Environ()), env...)
	b.env = append(b.env, "SKEIN_BIN="+skeinBin, "PATH="+strings.Join([]string{bin, filepath.Dir(mustLook(t, "git")), filepath.Dir(mustLook(t, "go")), filepath.Dir(mustLook(t, "sh"))}, string(os.PathListSeparator)),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")

	// the run logs: a bare origin, a seed that writes to it, the machine's clone of it
	origin := filepath.Join(tmp, "fleet.git")
	b.git(tmp, "init", "-q", "--bare", "-b", "main", origin)
	b.git(tmp, "clone", "-q", origin, b.seed)
	b.write(filepath.Join(b.seed, "docs", "runs", b.today+".md"), "NOW (e2e): nothing yet\n")
	b.git(b.seed, "add", "-A")
	b.git(b.seed, "commit", "-q", "-m", "a run log")
	b.git(b.seed, "push", "-q", "origin", "main")
	if err := os.MkdirAll(filepath.Dir(b.fleet), 0o750); err != nil {
		t.Fatal(err)
	}
	b.git(tmp, "clone", "-q", origin, b.fleet)

	// the project: a roster that names the run logs and an e2e, and the real Taskfile
	b.git(tmp, "init", "-q", "-b", "main", b.repo)
	b.write(filepath.Join(b.repo, "skein.toml"), "fleet = \"tidy\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[runs]\nrepo = \"me/fleet\"\n\n[agents]\ne2e = { kind = \"e2e\", repo = \"me/tidy\" }\n")
	for _, f := range []string{"Taskfile.yml"} {
		body, err := os.ReadFile(filepath.Join(b.root, f))
		if err != nil {
			t.Fatal(err)
		}
		b.write(filepath.Join(b.repo, f), string(body))
	}
	return b
}

func mustLook(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Fatalf("no %s: %v", name, err)
	}
	return p
}

func (b *proofBench) write(path, body string) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *proofBench) git(dir string, args ...string) string {
	b.t.Helper()
	c := exec.CommandContext(b.t.Context(), "git", args...) //nolint:gosec // git, with this test's own arguments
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
	b.write(filepath.Join(b.repo, name), name+"\n")
	b.git(b.repo, "add", "-A")
	b.git(b.repo, "commit", "-q", "-m", name)
	return b.git(b.repo, "rev-parse", "HEAD^{tree}")
}

// log adds lines to today's run log on the fleet's origin, and fetches the machine's clone.
func (b *proofBench) log(lines ...string) {
	b.t.Helper()
	path := filepath.Join(b.seed, "docs", "runs", b.today+".md")
	old, _ := os.ReadFile(path) // the seed wrote it
	b.write(path, string(old)+strings.Join(lines, "\n")+"\n")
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
	c := exec.CommandContext(b.t.Context(), b.task, "--dry", "--verbose", "register-placeholder", "ROOT="+b.root, "OUT="+isolate.TempDir(b.t)) //nolint:gosec // the go-task this clone pins, as go tool -n named it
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

// R9. A full push skips the full members for a tree a Go-tier proof names, through the real
// skein proven reading a real run log, and a tree with no proof line, or a proof a later failed
// line takes back, or a run log it cannot read, gets the full check. The release's own gate, the
// release task's Linux proof of this very tree, is TestReleaseTakesTheLinuxProofOfTheGoTiers.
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
	// skein proven gives each git read a few seconds, and one a loaded machine
	// outruns is no proof, rightly. So this yes is asked for again, within
	// five minutes, since a hosted Intel Mac has outrun a whole one, and what skein proven says is printed where it never comes.
	got := b.push("refs/heads/main")
	for by := time.Now().Add(5 * time.Minute); got != "proven" && time.Now().Before(by); {
		got = b.push("refs/heads/main")
	}
	if got != "proven" {
		t.Errorf("a proven tree pushed to main: %s, want proven; skein proven says:\n%s", got, b.said(proved))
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

// said is what skein proven prints for args, a tree and its flags, in the
// project's repo, its errors too, which the push tier drops.
func (b *proofBench) said(args ...string) string {
	b.t.Helper()
	c := exec.CommandContext(b.t.Context(), testkit.Build("./cmd/skein").Path(), append([]string{"proven"}, args...)...) //nolint:gosec // the skein this test built
	c.Dir, c.Env = b.repo, b.env
	out, err := c.CombinedOutput()
	return fmt.Sprintf("%s(%v)", out, err)
}

// hostedGH makes the forge's answer for tree in the bench's origin, acme/tidy: arts is its
// artifact list, and the run and commit behind it are a green drain run on a commit of that tree.
// It returns the file each call to gh is kept in.
func (b *proofBench) hostedGH(tree, arts string) (calls string) {
	b.t.Helper()
	const commit = "1111111111111111111111111111111111111111"
	dir := isolate.TempDir(b.t)
	calls = filepath.Join(dir, "calls")
	run := `{"id":9,"name":"test","head_branch":"drain-1","head_sha":"` + commit + `","status":"completed","conclusion":"success","event":"pull_request","path":".github/workflows/test.yml","created_at":"2026-12-09T10:00:00Z","updated_at":"2026-12-09T10:30:00Z","repository":{"full_name":"acme/tidy"},"head_repository":{"full_name":"acme/tidy"}}`
	routes := map[string]map[string]string{
		"api repos/acme/tidy/actions/artifacts?name=proved-tree-" + tree + "&per_page=100": {"out": arts},
		"api repos/acme/tidy/actions/runs/9":                                               {"out": run},
		"api repos/acme/tidy/git/commits/" + commit:                                        {"out": `{"sha":"` + commit + `","tree":{"sha":"` + tree + `"}}`},
	}
	body, err := json.Marshal(routes)
	if err != nil {
		b.t.Fatal(err)
	}
	table := filepath.Join(dir, "routes.json")
	b.write(table, string(body))
	b.env = append(b.env, "SKEIN_GH="+standin.Place(b.t, dir, "gh"), "SKEIN_FAKE_GH_ROUTES="+table, "SKEIN_FAKE_GH_CALLS="+calls)
	return calls
}

// R9. A push that carries a v* tag asks the forge for the tree's hosted proof, the drain's own
// green run, and skips the full members on a yes; a tree the forge holds no proved-tree artifact
// for, or whose proof the forge could not give, gets the full tier, and a push to main or a
// branch never asks the forge at all.
//
// What it costs when this fails: a tag's push runs the whole tier again on a tree the hosted
// proof already holds, or skips it on one nothing proved.
func TestATagPushReadsTheHostedProofAndNothingElseDoes(t *testing.T) {
	t.Parallel()
	b := newProofBench(t)
	b.git(b.repo, "remote", "add", "origin", "https://example.com/acme/tidy.git")
	tree := b.commit("hosted")
	art := `{"total_count":1,"artifacts":[{"name":"proved-tree-` + tree + `","expired":false,"workflow_run":{"id":9}}]}`
	calls := b.hostedGH(tree, art)
	asked := func() bool { _, err := os.Stat(calls); return err == nil }

	if got := b.push("refs/heads/main"); got != "full" || asked() {
		t.Errorf("a push to main with a hosted proof: %s, forge asked %v, want full and not asked", got, asked())
	}
	// a branch push the hook runs is push, where the machine's push weight applies; branch is a
	// branch's run by hand
	if got := b.push("refs/heads/topic"); got != "push" || asked() {
		t.Errorf("a branch push with a hosted proof: %s, forge asked %v, want push and not asked", got, asked())
	}
	began := time.Now()
	// A git call past its deadline is no proof, rightly, so this yes is asked
	// for again while skein proven says that is why, within five minutes, and
	// once more where it now answers yes, the slowness gone.
	got, spare := b.push("refs/tags/v0.0.1"), true
	for by := time.Now().Add(5 * time.Minute); got != "proven" && time.Now().Before(by); got = b.push("refs/tags/v0.0.1") {
		why := b.said("--hosted", tree)
		if strings.Contains(why, "deadline") {
			continue
		}
		if !spare || !strings.HasSuffix(why, "(<nil>)") {
			break
		}
		spare = false
	}
	if got != "proven" || !asked() {
		// the push drops skein's errors, so both its asks are made again for them
		forge, took := asked(), time.Since(began).Round(time.Second)
		t.Errorf("a tag's push with a hosted proof: %s, forge asked %v, after %s, want proven and asked; asked again, skein proven says:\n%s\nand with --hosted:\n%s",
			got, forge, took, b.said(tree), b.said("--hosted", tree))
	}

	// a tree with no proved-tree artifact is checked in full
	b.commit("unproved")
	other := b.git(b.repo, "rev-parse", "HEAD^{tree}")
	b.hostedGH(other, `{"total_count":0,"artifacts":[]}`)
	if got := b.push("refs/tags/v0.0.2"); got != "full" {
		t.Errorf("a tag's push of a tree with no hosted proof: %s, want full", got)
	}

	// a forge that answers nothing for the tree is no proof
	b.commit("unread")
	if got := b.push("refs/tags/v0.0.3"); got != "full" {
		t.Errorf("a tag's push when the forge could not be read: %s, want full", got)
	}
}
