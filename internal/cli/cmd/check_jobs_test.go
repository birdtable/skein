package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// showGit is a spec.Git whose Show is show, a default branch's files as
// a test gives them; nothing else of it is read here.
type showGit struct {
	spec.Git
	show func(ctx context.Context, clone, file string) ([]byte, error)
}

func (g showGit) Show(ctx context.Context, clone, file string) ([]byte, error) {
	return g.show(ctx, clone, file)
}

// check lists, per job, the scripts each glob catches among those the
// agents' repos declare at their default branch, and warns of a glob that
// catches more than one, of a gate no job catches and of a repo it could
// not read, which leaves the check green (G-537, R9).
//
// What it costs when this fails: Bash(npm run gates*) holds the heavy slot
// for gates:fast again, as on 26 Oct, and nothing a person runs shows it.
func TestCheckSaysWhatEachJobCatches(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	if err := os.MkdirAll(filepath.Join(cfg, "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	machineToml := "[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm run gates*)\"]\n"
	if err := os.WriteFile(filepath.Join(cfg, "skein", "machine.toml"), []byte(machineToml), 0o600); err != nil {
		t.Fatal(err)
	}
	var read []string
	swap[spec.Git](t, &GitRead, showGit{show: func(_ context.Context, clone, file string) ([]byte, error) {
		read = append(read, filepath.Base(clone)+"/"+file)
		switch {
		case strings.HasSuffix(clone, "shop"):
			return nil, errors.New("not a git repository")
		case strings.HasSuffix(clone, "web") && file == "package.json":
			return []byte(`{"scripts":{"gates":"a","gates:fast":"b","test:e2e":"c"}}`), nil
		}
		return nil, fmt.Errorf("no %s: %w", file, fs.ErrNotExist)
	}})
	out, code := capture(t, func() int { return Check(teams) })
	if code != 0 {
		t.Fatalf("exit %d: a listing is said, never a refusal\n%s", code, out)
	}
	says(t, "check", out,
		"jobs  heavy-test catches acme/web: npm run gates, npm run gates:fast",
		"jobs.heavy-test: Bash(npm run gates*) catches 2 scripts of acme/web: npm run gates, npm run gates:fast",
		"acme/web's npm run test:e2e looks like a gate, and no job catches it",
		"jobs: acme/shop's scripts can't be read at its default branch (package.json: not a git repository), so they are not listed; the jobs still hold by their globs",
	)
	if strings.Count(strings.Join(read, " "), "web/package.json") != 1 {
		t.Errorf("each repo is read once, whatever its agents: %q", read)
	}
}

// A machine whose jobs have no commands, or no jobs at all, reads no repo
// and says nothing of jobs.
//
// What it costs when this fails: check reads a repo and prints job lines for a machine that declares no job commands.
func TestCheckReadsNoRepoWithoutJobCommands(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	swap[spec.Git](t, &GitRead, showGit{show: func(context.Context, string, string) ([]byte, error) {
		t.Error("a repo was read with no job to match it")
		return nil, fs.ErrNotExist
	}})
	out, code := capture(t, func() int { return Check(teams) })
	if code != 0 || strings.Contains(out, "jobs") {
		t.Errorf("exit %d\n%s", code, out)
	}
}
