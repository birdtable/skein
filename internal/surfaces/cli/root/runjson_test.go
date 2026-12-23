package root

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// answered runs line at term and reads its stdout as one runDoc, failing
// where it is anything else.
func answered(t *testing.T, term look.Terminal, line string) (runDoc, string, int) {
	t.Helper()
	out, errOut, code := runOn(t, term, strings.Fields(line))
	d := json.NewDecoder(strings.NewReader(out))
	d.DisallowUnknownFields()
	var doc runDoc
	if err := d.Decode(&doc); err != nil || d.More() {
		t.Fatalf("%s: exit %d, stdout is no one object: %v\n%s\nstderr:\n%s", line, code, err, out, errOut)
	}
	return doc, errOut, code
}

// A command with no --json of its own answers one object for its run: a dry
// run's says so with what it would change, a failed one its error, reason and
// ending, and the exit code is the text form's. The person's lines are on
// stderr, and a terminal's width and colour are not in the answer.
//
// What it costs when this fails: a script that adds an agent reads a page of
// a person's lines, or an answer that moves with the window it was run in.
func TestACommandWithNoJSONOfItsOwnAnswersItsRun(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	t.Chdir(isolate.TempDir(t))
	painted := look.Terminal{Colour: true, ErrColour: true, ColourBits: 24, Width: 40, Height: 40, Unicode: true}
	for _, term := range []look.Terminal{{}, painted} {
		doc, errOut, code := answered(t, term, "fleet init --name tidy --repo me/tidy --json --dry-run")
		if code != 0 || !doc.DryRun || doc.Error != nil || doc.Reason != nil || doc.Ending.Code != 0 || len(doc.Changes) == 0 || len(doc.Lines) == 0 {
			t.Errorf("a dry init answers %+v, exit %d\n%s", doc, code, errOut)
		}
		if all := strings.Join(append(slices.Clone(doc.Lines), doc.Changes...), "\n"); strings.Contains(all, "\x1b") || !slices.ContainsFunc(doc.Changes, func(l string) bool { return strings.Contains(l, "skein.toml") }) {
			t.Errorf("a dry init's lines carry an escape, or name no skein.toml:\n%q", all)
		}
		if !strings.Contains(errOut, "skein.toml") {
			t.Errorf("the person's lines are not on stderr:\n%s", errOut)
		}
	}
	doc, errOut, code := answered(t, look.Terminal{}, "fleet check --json")
	if code == 0 || doc.DryRun || doc.Ending.Code != code || doc.Error == nil || !strings.Contains(*doc.Error, "skein.toml") || doc.Reason == nil || !strings.Contains(errOut, "reason: "+*doc.Reason) {
		t.Errorf("check with no roster answers %+v, exit %d\n%s", doc, code, errOut)
	}
	for line, want := range map[string]reasons.Token{"agent remove a b --json": reasons.CauseUsage, "agent remove --json": reasons.CauseNoName} {
		if doc, _, code := answered(t, look.Terminal{}, line); code != 2 || doc.Reason == nil || *doc.Reason != string(want) || doc.Changes == nil || doc.Lines == nil {
			t.Errorf("%s, which the tree refuses, answers %+v, exit %d, want the reason %s", line, doc, code, want)
		}
	}
}

// An applied run's answer holds each change it made once, in order, and says
// it was no dry run. Under --quiet too, where the lines are the closing words
// alone.
//
// What it costs when this fails: a script reads that nothing changed after a
// command that changed something.
func TestAnAppliedRunsAnswerHoldsItsChanges(t *testing.T) { //nolint:paralleltest // it swaps the session, and answering and ui.Run are the run's
	useConsole(t, cmd.Console())
	was, ended, ran := answering, ui.Ended.Load(), ui.Run
	t.Cleanup(func() { answering = was; ui.Ended.Store(ended); ui.Run = ran })
	for quiet, lines := range map[bool]int{false: 3, true: 1} {
		ui.Run.Quiet = quiet
		cmd.SetConsole(cmd.NewConsole(look.Out(new(nopWriter)), look.Err(new(nopWriter))))
		c := acts(&cobra.Command{Use: "mend", RunE: func(*cobra.Command, []string) error {
			cmd.Console().Change("mend hub  its folder")
			cmd.Console().Change("mend builder  its folder")
			ui.Done("2 mended").Print()
			return nil
		}})
		runJSON(c)
		root := &cobra.Command{Use: "skein"}
		root.PersistentFlags().Bool(flagJSON, false, "") // the root's, as globalFlags declares it
		root.AddCommand(c)
		root.SetArgs([]string{"mend", "--json"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		d := runOf(answering, "acme", "", 0)
		if d.DryRun || !slices.Equal(d.Changes, []string{"mend hub  its folder", "mend builder  its folder"}) || len(d.Lines) != lines || !strings.Contains(d.Lines[lines-1], "2 mended") {
			t.Errorf("quiet %v: the answer is %+v", quiet, d)
		}
	}
}

// A command that changes one agent answers that agent's line beside what it
// changed: planned in a dry run, its own word once done, and refused with a
// reason where it fell short. One that changes none has no agents, and a line
// the tree refuses has [].
//
// What it costs when this fails: a script that reads every verb's agents
// finds none after an add, and cannot tell a refused one from a done one.
func TestAVerbThatChangesAnAgentAnswersItsLine(t *testing.T) { // it swaps os.Args and the process's streams, as the binary has them
	t.Setenv("XDG_CONFIG_HOME", isolate.TempDir(t))
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	roster := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/acme\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		line, name, result string
		code               int
	}{
		{"agent add web --kind builder --dry-run", "web", ui.ResultPlanned, 0},
		{"agent add web --kind builder", "web", ui.ResultAdded, 0},
		{"agent add web --kind builder", "web", ui.ResultRefused, 2},
		{"agent rename nobody fixer", "nobody", ui.ResultRefused, 2},
		{"agent remove nobody --dry-run", "nobody", ui.ResultRefused, 2},
	} {
		doc, errOut, code := answered(t, look.Terminal{}, c.line+" --json --file "+filepath.ToSlash(roster))
		if code != c.code || doc.Fleet != "acme" || len(doc.Agents) != 1 || doc.Agents[0].Name != c.name || doc.Agents[0].Result != c.result {
			t.Errorf("%s: exit %d answers %+v\n%s", c.line, code, doc, errOut)
			continue
		}
		a, fell := doc.Agents[0], c.result == ui.ResultRefused
		if (a.Reason != nil) != fell || (a.Retry != nil) != fell || fell && *a.Reason != *doc.Reason {
			t.Errorf("%s: its line %+v and the run's reason %v disagree", c.line, a, doc.Reason)
		}
	}
	if doc, _, _ := answered(t, look.Terminal{}, "agent remove a b --json"); doc.Agents == nil || len(doc.Agents) != 0 {
		t.Errorf("a line the tree refuses answers the agents %+v, want []", doc.Agents)
	}
	if doc, _, _ := answered(t, look.Terminal{}, "fleet check --json --file "+filepath.ToSlash(roster)); doc.Agents != nil {
		t.Errorf("fleet check, which changes no agent, answers the agents %+v", doc.Agents)
	}
}

// Each verb that changes an agent is a command of the tree, names the agent
// its line is of, and says its own word of the closed set where it is done.
//
// What it costs when this fails: an import answers under the session's id, or
// a removed agent reads as refused.
func TestAVerbThatChangesAnAgentNamesIt(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	seen := map[string]bool{}
	for line, want := range map[string][2]string{
		"agent add web --kind builder": {"web", ui.ResultAdded},
		"agent import 6f1c --as web":   {"web", ui.ResultImported},
		"agent remove web":             {"web", ui.ResultRemoved},
		"agent rename web fixer":       {"web", ui.ResultRenamed},
		"assign web 41":                {"web", ui.ResultAssigned},
		"agent show web":               {"", ""},
	} {
		c, rest, err := newRoot("dev", "").Find(strings.Fields(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if err := c.ParseFlags(rest); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if got := changedBy(c, c.Flags().Args()); got != want[0] {
			t.Errorf("%s is of %q, want %q", line, got, want[0])
		}
		if want[0] == "" {
			continue
		}
		seen[pathOf(c)] = true
		if got := resultFor(asking{verb: pathOf(c)}, 0, ""); got != want[1] || !slices.Contains(ui.Results(), got) {
			t.Errorf("%s, done, says %q, want %q", line, got, want[1])
		}
		if got := resultFor(asking{verb: pathOf(c)}, 5, reasons.CauseRefused); got != ui.ResultRefused {
			t.Errorf("%s, refused, says %q", line, got)
		}
	}
	if len(seen) != len(changeVerbs()) {
		t.Errorf("the lines cover %v of %v", seen, changeVerbs())
	}
}
