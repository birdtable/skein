package root

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// withoutJSON are the commands that take no --json yet. The list only
// shrinks: a command that gains the flag comes off it, and a new command
// brings its own --json rather than a line here.
func withoutJSON() []string {
	return []string{
		"add",
		"adopt",
		"assign",
		"check",
		"config",
		"down",
		"hook",
		"hook claude",
		"hook list",
		"init",
		"job stop",
		"open",
		"park",
		"projects",
		"projects add",
		"projects forget",
		"proven",
		"prune",
		"release",
		"remove",
		"rename",
		"run",
		"send",
		"setup",
		"stop",
		"team",
		"tui",
		"view",
		"wait",
	}
}

// endingLines are the command lines whose --json is read, by command.
func endingLines() map[string][][]string {
	return map[string][][]string{
		"config diff": {{"hub", "--file", "skein.toml"}},
		"config show": {{"hub", "--file", "skein.toml"}},
		"doctor":      {{"--file", "skein.toml"}, {"--edges", "--file", "skein.toml"}},
		"job":         {{}},
		"plan":        {{"--file", "skein.toml"}, {"--capacity", "box"}},
		"status":      {{"--file", "skein.toml"}},
		"verify":      {{"--file", "skein.toml"}},
		"version":     {{}},
	}
}

// withoutEnding are the commands whose --json carries no ending yet. The
// list only shrinks.
func withoutEnding() []string { return []string{"report", "start", "up", "usage"} }

type noLines struct{}

func (noLines) Ledger(context.Context, string, string, io.Writer) error { return nil }

// stdoutOf is what argv prints on stdout and the code it exits with.
func stdoutOf(t *testing.T, argv []string) (string, int) {
	t.Helper()
	out, err := os.Create(filepath.Join(isolate.TempDir(t), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout                   //nolint:forbidigo // the commands print to the process's stream
	os.Stdout = out                    //nolint:forbidigo // as above
	defer func() { os.Stdout = was }() //nolint:forbidigo // as above
	tree := newRoot("dev", "")
	tree.SetArgs(argv)
	code := exitFor(tree.Execute())
	b, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b), code
}

// Every command a person can run takes --json, but for the ones listed, and
// each --json is one object that carries, under one key, the word and the
// code the run ends on.
//
// What it costs when this fails: a command arrives that a script can only
// read by taking its words apart, or whose answer does not say how the run
// ended.
func TestEveryCommandTakesJSON(t *testing.T) { //nolint:paralleltest // serial: it builds the command tree, which sets the package's rerun, and sets the environment, the folder, the ledger's client and the process's stdout
	var lack, take []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" {
				continue
			}
			if name := strings.TrimPrefix(sub.CommandPath(), sub.Root().Name()+" "); sub.Runnable() && sub.Flags().Lookup("json") == nil {
				lack = append(lack, name)
			} else if sub.Runnable() {
				take = append(take, name)
			}
			walk(sub)
		}
	}
	walk(newRoot("dev", ""))
	listed := withoutJSON()
	for _, name := range lack {
		if !slices.Contains(listed, name) {
			t.Errorf("%s takes no --json: give it one", name)
		}
	}
	for _, name := range listed {
		if !slices.Contains(lack, name) {
			t.Errorf("%s is listed as taking no --json, and takes it or is gone: take it off withoutJSON", name)
		}
	}
	readEndings(t, take)
}

// readEndings runs the line of each command that takes --json and holds its
// answer to the code it exits with.
func readEndings(t *testing.T, take []string) {
	t.Helper()
	lines, later := endingLines(), withoutEnding()
	for _, name := range take {
		if (lines[name] == nil) != slices.Contains(later, name) {
			t.Errorf("%s takes --json: give it a line in endingLines", name)
		}
	}
	t.Setenv("SKEIN_TMUX", standin.Place(t, isolate.TempDir(t), "tmux"))
	t.Setenv("SKEIN_FAKE_TMUX_DIR", isolate.TempDir(t))
	dir := isolate.TempDir(t)
	t.Chdir(dir)
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, isolate.TempDir(t))
	}
	machine := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "skein", "machine.toml")
	if err := os.MkdirAll(filepath.Dir(machine), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		filepath.Join(dir, "skein.toml"): roster,
		machine:                          "[profiles.box]\nram = \"64G\"\ncores = 8\nreserve = \"8G\"\nheadroom = 0.2\nswap = \"some\"\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	was := cmd.EngineLedger
	t.Cleanup(func() { cmd.EngineLedger = was })
	cmd.EngineLedger = func(string) spec.EngineLedger { return noLines{} }

	for _, name := range slices.Sorted(maps.Keys(lines)) {
		for _, args := range lines[name] {
			argv := append(append(strings.Fields(name), args...), "--json")
			out, code := stdoutOf(t, argv)
			var got map[string]json.RawMessage
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Errorf("%v (exit %d): not one object: %v\n%s", argv, code, err, out)
				continue
			}
			var told ending.Told
			if err := json.Unmarshal(got[ending.Key], &told); err != nil || told != ending.Tell(code) {
				t.Errorf("%v exits %d and says %s of it: %v", argv, code, got[ending.Key], err)
			}
		}
	}
}
