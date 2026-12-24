package root

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// skein --help ends on the global flags, each with what it does: its FLAGS
// block is testdata/golden/global-flags.txt. SKEIN_GOLDEN=write writes it
// again for review.
//
// What it costs when this fails: a flag every command takes is one nobody
// can find, or its line says what it no longer does.
func TestGoldenGlobalFlags(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	out, _, code := runStreams(t, []string{"--help"})
	_, block, found := strings.Cut(out, "FLAGS  \n")
	if code != 0 || !found {
		t.Fatalf("skein --help: exit %d, no FLAGS block:\n%s", code, out)
	}
	got := strings.Join(linesOf(block), "\n") + "\n"
	p := filepath.Join("testdata", "golden", "global-flags.txt")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v: run it with SKEIN_GOLDEN=write", err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != got {
		t.Errorf("the global flags moved: run it with SKEIN_GOLDEN=write and read the diff\n%s\nwant\n%s", got, want)
	}
}

// Every command takes every global flag, and none has one of its own by the
// same name.
//
// What it costs when this fails: --plain is right on one command and an
// unknown flag on the next.
func TestEveryCommandTakesTheGlobalFlags(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	root := newRoot("dev", "")
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			walk(sub)
		}
		if c.DisableFlagParsing {
			return // the forge program's line is its own
		}
		if err := c.ParseFlags(nil); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"file", "project", flagFleet, flagDryRun, flagQuiet, flagJSON, flagPlain, flagNoColor, flagNoInput, flagYes, flagDebug, flagVersion} {
			line := c.CommandPath() + " --" + name
			if same := c.Flags().Lookup(name) == root.PersistentFlags().Lookup(name); !same {
				t.Errorf("%s is not the global flag", line)
			}
		}
		for short, name := range map[string]string{"n": flagDryRun, "q": flagQuiet, "y": flagYes} {
			if f := c.Flags().ShorthandLookup(short); f == nil || f.Name != name {
				t.Errorf("%s: -%s is not --%s", c.CommandPath(), short, name)
			}
		}
	}
	walk(root)
}

// --plain at a terminal prints what a pipe gets, byte for byte, and
// --no-color the terminal's lines with no escape in them. Neither says a word
// of its own.
//
// What it costs when this fails: a script that reads --plain breaks on the
// width of the window it was run in.
func TestPlainIsAPipesOutputAndNoColorHasNoEscape(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	at := look.Terminal{Colour: true, ErrColour: true, ColourBits: 24, Width: 60, Height: 40, Unicode: true}
	for _, line := range []string{"job", "version", "fleet check --file no-such-roster.toml", "agent pause --help"} {
		args := strings.Fields(line)
		piped, pipedErr, code := runStreams(t, args)
		plain, plainErr, plainCode := runOn(t, at, append(slices.Clone(args), "--plain"))
		if plain != piped || plainErr != pipedErr || code != plainCode {
			t.Errorf("%s --plain at a terminal: exit %d\n%q\n%q\nwant a pipe's, exit %d\n%q\n%q", line, plainCode, plain, plainErr, code, piped, pipedErr)
		}
		if out, errOut, _ := runOn(t, at, append(slices.Clone(args), "--no-color")); strings.Contains(out+errOut, "\x1b") {
			t.Errorf("%s --no-color prints an escape:\n%q\n%q", line, out, errOut)
		}
	}
}

// --debug says on stderr where the time went, and stdout is what it is
// without the flag; the run after it is not traced.
//
// What it costs when this fails: a script that adds --debug to find a slow
// call reads the trace as the answer.
func TestDebugSpeaksOnStderrAlone(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	want, quiet, code := runStreams(t, []string{"job"})
	out, errOut, debugCode := runStreams(t, []string{"job", "--debug"})
	if out != want || debugCode != code || !strings.Contains(errOut, "trace command job") {
		t.Errorf("job --debug: exit %d\nstdout %q, want %q\nstderr %q", debugCode, out, want, errOut)
	}
	if _, after, _ := runStreams(t, []string{"job"}); after != quiet {
		t.Errorf("the run after a --debug one says %q on stderr, want %q", after, quiet)
	}
}

// --version prints the build on any command, and that command does not run,
// whatever else its line lacks.
//
// What it costs when this fails: a check of an install starts a fleet.
func TestVersionRunsNoCommand(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	want, _, _ := runStreams(t, []string{"version"})
	for _, line := range []string{"--version", "fleet start --apply --version", "agent send --version"} {
		if out, errOut, code := runStreams(t, strings.Fields(line)); code != 0 || out != want {
			t.Errorf("%s: exit %d\n%q\n%q\nwant %q", line, code, out, errOut, want)
		}
	}
	doc, _, _ := runStreams(t, []string{"version", "--json"})
	if out, _, code := runStreams(t, []string{"fleet", "start", "-n", "--version", "--json"}); code != 0 || out != doc || doc == want {
		t.Errorf("plan --version --json: exit %d\n%q\nwant %q", code, out, doc)
	}
	if e := readEarly([]string{"job", "x", "--", "go", "--version"}); e != (early{}) {
		t.Errorf("a job's own flags are read as skein's: %+v", e)
	}
	if e := readEarly([]string{"forge", "--version", "--debug"}); e != (early{}) {
		t.Errorf("the forge program's flags are read as skein's: %+v", e)
	}
}

// Two global flags that say two things are a usage error naming both, before
// anything runs, and so is a dry run of a job, which has none.
//
// What it costs when this fails: --dry-run beside --apply stops an agent, or
// a job's command runs for a person who asked what it would do.
func TestGlobalFlagsThatDisagreeAreRefused(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for line, want := range map[string][]string{
		"agent --json --plain":                           {"--json", "--plain"},
		"agent stop hub --dry-run --apply":               {"--dry-run", "--apply"},
		"agent stop hub -n --apply":                      {"--dry-run", "--apply"},
		"agent stop hub --apply=false":                   {"--dry-run", "--apply"},
		"prune --yes --dry-run":                          {"--dry-run", "--yes"},
		"data restore -y -n":                             {"--dry-run", "--yes"},
		"engine stop --with-agents -y -n":                {"--dry-run", "--yes"},
		"agent stop hub -y -n":                           {"--dry-run", "--yes"},
		"hook claude Stop -n":                            {"--dry-run"},
		"job heavy-test -n -- true":                      {"--dry-run"},
		"agent --fleet acme --project zeta":              {"skein --project: now --fleet"},
		"agent pause hub --apply -n --json":              {"--dry-run", "--apply"},
		"agent --fleet no-such-fleet":                    nil,
		"fleet start --fleet acme --project zeta --json": {"skein --project: now --fleet"},
	} {
		out, errOut, code := runStreams(t, strings.Fields(line))
		if code != 2 {
			t.Errorf("%s: exit %d, want usage\n%s%s", line, code, out, errOut)
		}
		for _, w := range want {
			if !strings.Contains(out+errOut, w) {
				t.Errorf("%s: lacks %q:\n%s%s", line, w, out, errOut)
			}
		}
	}
}

// The line a dry run ends on is the one that applies it, so it leaves
// --dry-run out and keeps the rest.
//
// What it costs when this fails: the line a person copies is refused.
func TestADryRunsLineLeavesDryRunOut(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	c, rest, err := newRoot("dev", "").Find([]string{"agent", "stop", "hub", "-n", "--fleet", "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ParseFlags(rest); err != nil {
		t.Fatal(err)
	}
	if got := typedLine(c, c.Flags().Args()); got != "skein agent stop hub --fleet acme" {
		t.Errorf("the line is %q", got)
	}
}

// --quiet leaves a failed run's reason line, its error and its exit code as
// they are, on an applied run and on a read.
//
// What it costs when this fails: an agent that runs skein quietly can't tell
// whether to try again.
func TestQuietKeepsTheReasonAndTheExit(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for _, line := range []string{"agent stop hub --apply", "fleet start --apply", "fleet check", "assign hub 41 --apply"} {
		args := append(strings.Fields(line), "--file", "no-such-roster.toml")
		_, wantErr, want := runStreams(t, args)
		_, errOut, code := runStreams(t, append(args, "-q"))
		if code != want || code == 0 || errOut != wantErr || !strings.Contains(errOut, "reason: ") || !strings.Contains(errOut, "retry: ") {
			t.Errorf("%s -q: exit %d, want %d\n%s\nwant\n%s", line, code, want, errOut, wantErr)
		}
	}
}

// A read's answer says it was a dry run where --dry-run was given, as a
// command that writes does.
//
// What it costs when this fails: a script that asked for a dry run is told
// it had a real one.
func TestADryRunOfAReadSaysSo(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for line, want := range map[string]bool{"fleet list --json": false, "fleet list --json -n": true, "assign hub 41 --json": true} {
		if doc, _, _ := answered(t, look.Terminal{}, line); doc.DryRun != want {
			t.Errorf("%s: dry_run %v, want %v", line, doc.DryRun, want)
		}
	}
}

// Under --quiet an applied run that did it all says its closing words alone,
// one that fell short says every line, and a dry run is as it was.
//
// What it costs when this fails: a quiet run that failed does not say which
// agent it failed for, or a quiet dry run shows no plan.
func TestAQuietRunSaysHowItEnded(t *testing.T) { //nolint:paralleltest // it swaps the session, and ui.Run is the run's
	useConsole(t, cmd.Console())
	wasRun, wasEnded := ui.Run, ui.Ended.Load()
	t.Cleanup(func() { ui.Run = wasRun; ui.Ended.Store(wasEnded) })
	fell := errors.New("fell short")
	for _, c := range []struct {
		name           string
		quiet, applied bool
		err            error
		words, lines   bool // whether the run closes on words, and whether its lines are said
	}{
		{"quiet and done", true, true, nil, true, false},
		{"quiet and fell short", true, true, fell, true, true},
		{"quiet with no closing words", true, true, nil, false, true},
		{"quiet and dry", true, false, nil, true, true},
		{"not quiet", false, true, nil, true, true},
	} {
		ui.Run.Quiet = c.quiet
		ui.Ended.Store(nil)
		var said strings.Builder
		cmd.SetConsole(cmd.NewConsole(look.Out(&said)))
		err := quietly(c.applied, func() error {
			cmd.Console().Change("close hub  stood down clean")
			if c.words {
				ui.Done("1 agent stood down").Print()
			}
			return c.err
		})
		got := said.String()
		if !errors.Is(err, c.err) || strings.Contains(got, "stood down clean") != c.lines || strings.Count(got, "1 agent stood down") != map[bool]int{true: 1}[c.words] {
			t.Errorf("%s: %v\n%s", c.name, err, got)
		}
	}
}

// A run given --json says so to the command, which words its lines for the
// program that reads them, and asks nothing; one without it does not.
//
// What it costs when this fails: a fleet's start run by the app ends on words
// the app does not know, and a fleet that runs is not said to.
func TestACommandKnowsItAnswersAProgram(t *testing.T) { //nolint:paralleltest // ui.Run is the run's
	was := ui.Run
	t.Cleanup(func() { ui.Run = was })
	for _, asks := range []bool{true, false} {
		c, _, err := newRoot("", "").Find(names.Argv(names.Up))
		if err != nil {
			t.Fatal(err)
		}
		if asks {
			err = c.ParseFlags([]string{dashJSON})
		}
		if err = errors.Join(err, checkGlobals(c, nil)); err != nil || ui.Run.JSON != asks || ui.Run.NoInput != asks {
			t.Errorf("--json %v: %v, and the command reads %+v", asks, err, ui.Run)
		}
	}
}
