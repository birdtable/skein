package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// secretsLines are the secrets-history member's hatch secrets lines (A-24, #3538), each as the
// arguments it passes, with the pinned gitleaks named by its path in root and .gitleaks.toml by
// config: the Taskfile's lines, read from it, so the test runs what the member runs.
func secretsLines(t *testing.T, root, config string) [][]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s+CMD: '(\{\{\.HATCH\}\} secrets --ref HEAD .*)'$`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("the Taskfile's secrets-history runs no hatch secrets over HEAD's history")
	}
	var out [][]string
	for line := range strings.SplitSeq(m[1], " && ") {
		line = strings.ReplaceAll(strings.TrimPrefix(line, "{{.HATCH}} "), "{{.GITLEAKS}}", filepath.Join(root, ".tools", "bin", "gitleaks"))
		args := strings.Fields(line)
		for i, a := range args {
			if a == ".gitleaks.toml" {
				args[i] = config
			}
		}
		out = append(out, args)
	}
	return out
}

// secretsIn runs secrets-history's hatch lines over a throwaway repo, with the repo's own gitleaks
// rules and its pinned gitleaks and hatch. The repo's main branch holds one clean commit, unless
// empty; setup gets a git runner to add more. ok is true only when every line is green.
func secretsIn(t *testing.T, empty bool, setup func(git func(args ...string), dir string)) (out string, ok bool) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return secretsRun(t, root, filepath.Join(root, ".gitleaks.toml"), empty, setup)
}

// noGitleaks is whether gitleaks-bin has not built the pinned gitleaks in
// .tools/bin, which the test logs and then holds nothing more: a control
// that records, never a skip.
func noGitleaks(t *testing.T) bool {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".tools", "bin", "gitleaks")); err != nil {
		t.Logf("no pinned gitleaks in .tools/bin, so nothing here to scan: task secrets-history builds it (%v)", err)
		return true
	}
	return false
}

// secretsRun is secretsIn with the config the lines pass in place of .gitleaks.toml.
func secretsRun(t *testing.T, root, config string, empty bool, setup func(git func(args ...string), dir string)) (out string, ok bool) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, ".tools", "bin", "gitleaks")); err != nil {
		t.Fatalf("no pinned gitleaks in .tools/bin (a test asks noGitleaks first): %v", err)
	}
	dir := t.TempDir()
	env := slices.Concat(testkit.Clean(os.Environ()), []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com"})
	git := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir, c.Env = dir, env
		if o, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	git("init", "-q", "-b", "main")
	if !empty {
		if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("nothing here\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "-q", "-m", "clean")
	}
	setup(git, dir)
	ok = true
	for _, args := range secretsLines(t, root, config) {
		c := exec.CommandContext(t.Context(), "go", slices.Concat([]string{"tool", "-modfile=" + filepath.Join(root, "tools", "hatch.mod"), "hatch"}, args, []string{"--dir", dir})...) //nolint:gosec // the lines secrets-history runs, read from the Taskfile
		c.Dir, c.Env = root, env
		o, err := c.CombinedOutput()
		out += string(o)
		if err != nil {
			ok = false
		}
	}
	return out, ok
}

// a value the repo's assigned-secret rule reads, built here so this file holds none
func leak() string { return "api_key = \"" + strings.Repeat("q7x9", 4) + "\"\n" }

func commitLeak(t *testing.T, git func(args ...string), dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "leak.txt"), []byte(leak()), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "leak.txt")
	git("commit", "-q", "-m", "leak")
}

// What it cost (B-578): one agent's unpushed commit on its own branch failed another agent's
// push of an unrelated PR, because the scan read every ref in the shared clone.
func TestASecretOnAnotherRefDoesNotFailThePush(t *testing.T) {
	if noGitleaks(t) {
		return
	}
	out, ok := secretsIn(t, false, func(git func(args ...string), dir string) {
		git("checkout", "-q", "-b", "other")
		commitLeak(t, git, dir)
		git("checkout", "-q", "main")
	})
	if !ok {
		t.Errorf("a secret on another branch failed the scan of main:\n%s", out)
	}
}

func TestASecretInThePushedHistoryFailsIt(t *testing.T) {
	if noGitleaks(t) {
		return
	}
	out, ok := secretsIn(t, false, func(git func(args ...string), dir string) {
		commitLeak(t, git, dir)
		git("rm", "-q", "leak.txt")
		git("commit", "-q", "-m", "remove it")
	})
	if ok {
		t.Errorf("a secret in an ancestor commit passed:\n%s", out)
	}
}

// hatch secrets --tree reads the tracked files as they are on disk, unstaged edits included; an
// untracked file is not read (A-24).
func TestASecretInTheWorkingTreeFailsIt(t *testing.T) {
	if noGitleaks(t) {
		return
	}
	out, ok := secretsIn(t, false, func(_ func(args ...string), dir string) {
		if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(leak()), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if ok {
		t.Errorf("an unstaged secret in a tracked file passed:\n%s", out)
	}
}

// R9: a scan that cannot work out what to read refuses.
func TestTheSecretsScanFailsClosedWithNoHead(t *testing.T) {
	if noGitleaks(t) {
		return
	}
	if out, ok := secretsIn(t, true, func(func(args ...string), string) {}); ok {
		t.Errorf("a repo with no commit passed:\n%s", out)
	}
}

// A-24: a line whose config came out empty (an unset variable, a path lost in a rewrite) is red,
// never a scan with gitleaks' defaults that leaves out skein's own rules.
func TestASecretsScanWithAnEmptyConfigIsRed(t *testing.T) {
	t.Parallel()
	if noGitleaks(t) {
		return
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := secretsRun(t, root, "", false, func(func(args ...string), string) {}); ok {
		t.Errorf("secrets-history's lines with an empty config passed:\n%s", out)
	}
}

// A-24: scripts/secrets is gone, and secrets-history runs hatch secrets over HEAD's history and
// the tracked files, never a gitleaks line of its own.
func TestSecretsHistoryRunsHatchSecretsAlone(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "scripts", "secrets")); err == nil {
		t.Error("scripts/secrets is back; secrets-history runs hatch secrets (A-24)")
	}
	var modes []string
	for _, args := range secretsLines(t, root, ".gitleaks.toml") {
		modes = append(modes, args[1]+" "+args[2])
	}
	if !slices.Equal(modes, []string{"--ref HEAD", "--tree --config"}) {
		t.Errorf("secrets-history's hatch lines scan %q, want --ref HEAD and --tree", modes)
	}
	tf, err := os.ReadFile(filepath.Join(root, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(tf), "scripts/secrets") || regexp.MustCompile(`\{\{\.GITLEAKS\}\} (git|dir|detect)\b`).Match(tf) {
		t.Error("the Taskfile runs scripts/secrets or a gitleaks scan of its own")
	}
}
