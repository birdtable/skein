package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// lefthookShimText is the shim's own text, below the line that names its shell.
const lefthookShimText = `if ! command -v lefthook >/dev/null 2>&1; then
  echo "Can't find lefthook in PATH"
  exit 0
fi
exec lefthook run "pre-commit" "$@"
`

// putFile writes body to path, making its folder.
func putFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// #415: doctor finds, before an agent's first push, a hook that fails for
// want of a program and not for the code, and tells the two causes apart:
// a repo that tracks a hook manager's config whose program is not on the
// agent's PATH (install it, or add its folder to the roster's env PATH), and
// a shim of a manager whose config the repo does not track, which runs nothing
// and is the project's to remove (skein never removes a hook). It names the
// agents and the hook, and writes nothing.
//
// What it costs when this fails: an agent whose hook fails for want of lefthook
// commits with --no-verify, and nothing told it or its lead why.
func TestDoctorTellsADeclaredManagerWhoseProgramIsMissingFromAnOrphanShim(t *testing.T) {
	// the agents' PATH is the roster's, a folder without lefthook, whatever
	// this machine has
	bin := t.TempDir()
	roster := strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1)
	p := newProject(t, strings.Replace(roster, "[agents]", fmt.Sprintf("[defaults]\nenv = { PATH = %q }\n\n[agents]", bin), 1))
	hub, builder := p.worktree(t, "hub"), p.worktree(t, "builder")
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "" })
	t.Cleanup(spec.RegisterHooks(gitread.HookPort{}))
	// builder's repo tracks the manager's config; hub's has only the shim
	putFile(t, filepath.Join(builder, "lefthook.yml"), "pre-commit:\n  commands: {}\n")
	git(t, builder, "add", "lefthook.yml")
	for _, hook := range []string{filepath.Join(builder, ".git", "hooks", "pre-commit"), filepath.Join(hub, ".git", "hooks", "prepare-commit-msg")} {
		if err := os.MkdirAll(filepath.Dir(hook), 0o700); err != nil {
			t.Fatal(err)
		}
		isolate.Script(t, hook, lefthookShimText)
	}

	w := strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	for _, want := range []string{
		"builder: this repo's pre-commit hook needs lefthook, which is not on their PATH, so the hook fails for want of it and not for the code: install it, or add its folder to the roster's env PATH",
		"hub: this repo's prepare-commit-msg hook is a lefthook shim and the repo tracks no lefthook config, so it runs nothing. It exits 0 when lefthook is missing, so it guards nothing.",
		"Remove the shim (",
		"skein never removes a hook",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings lack %q:\n%s", want, w)
		}
	}
	if _, err := os.Stat(filepath.Join(builder, ".git", "hooks", "pre-commit")); err != nil {
		t.Errorf("doctor touched a hook: %v", err)
	}

	// with the program on the PATH the declared case is gone, and the orphan is
	// still an orphan
	isolate.Script(t, filepath.Join(bin, "lefthook"), "exit 0\n")
	w = strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	if strings.Contains(w, "needs lefthook") || !strings.Contains(w, "hub: this repo's prepare-commit-msg hook is a lefthook shim") {
		t.Errorf("with lefthook on the PATH:\n%s", w)
	}
}

// hookReader is a spec.HookReader that returns its findings, or its error,
// and records each folder it was asked for with the PATH it was handed.
type hookReader struct {
	finds []spec.HookFinding
	err   func(dir string) error
	asked *[]string
}

func (r hookReader) HookFindings(_ context.Context, dir, path string) ([]spec.HookFinding, error) {
	*r.asked = append(*r.asked, filepath.Base(dir)+" "+path)
	if r.err != nil {
		if err := r.err(dir); err != nil {
			return nil, err
		}
	}
	return r.finds, nil
}

// A roster's env PATH is the agent's PATH, not skein's own: the program is
// looked for where the session will look. Agents that share a repo (their
// worktrees share its hooks) are one finding naming them both; a folder that
// is not there yet has no hooks to find; and a repo that git cannot read is
// said and not assumed fine.
//
// What it costs when this fails: doctor looks for lefthook on skein's PATH
// and not the agent's, or says one repo's shim once per agent.
func TestTheFindingGroupsAgentsOfOneRepoAndUsesTheRostersPath(t *testing.T) {
	roster := strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1)
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "" })
	finding := []spec.HookFinding{{Hook: "pre-commit", Path: "/repo/.git/hooks/pre-commit", Kind: spec.HookNeedsProgram, Need: "lefthook"}}
	var asked []string
	p := newProject(t, roster)
	p.worktree(t, "hub")
	restore := spec.RegisterHooks(hookReader{finds: finding, asked: &asked, err: func(dir string) error {
		if filepath.Base(dir) == "builder" {
			return fmt.Errorf("%w: %s", spec.ErrNoFolder, dir)
		}
		return nil
	}})
	w := strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	if !strings.Contains(w, "hub: this repo's pre-commit hook needs lefthook") || strings.Contains(w, "builder:") {
		t.Errorf("a folder that is not there:\n%s", w)
	}
	restore()

	both := newProject(t, roster)
	defer spec.RegisterHooks(hookReader{finds: finding, asked: &asked})()
	if w = strings.Join(ReadDoctor(context.Background(), time.Now, both.file).Warnings, "\n"); strings.Count(w, "needs lefthook") != 1 || !strings.Contains(w, "hub, builder: this repo's pre-commit hook needs lefthook") {
		t.Errorf("two agents of one repo:\n%s", w)
	}

	// the roster's env PATH is the session's PATH, and skein's own without one
	asked = nil
	withPath := newProject(t, strings.Replace(roster, "[agents]", "[defaults]\nenv = { PATH = \"/box/bin\" }\n\n[agents]", 1))
	ReadDoctor(context.Background(), time.Now, withPath.file)
	if want := []string{"hub /box/bin", "builder /box/bin"}; !slices.Equal(asked, want) {
		t.Errorf("the roster's PATH: asked %q, want %q", asked, want)
	}
	asked = nil
	ReadDoctor(context.Background(), time.Now, both.file)
	if want := "hub " + os.Getenv("PATH"); len(asked) == 0 || asked[0] != want {
		t.Errorf("skein's own PATH: asked %q, want %q first", asked, want)
	}

	defer spec.RegisterHooks(hookReader{asked: &asked, err: func(string) error { return errors.New("git: not a repository") }})()
	if w = strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n"); !strings.Contains(w, "hub: its repo's hooks could not be read: git: not a repository") {
		t.Errorf("an unreadable repo:\n%s", w)
	}
}
