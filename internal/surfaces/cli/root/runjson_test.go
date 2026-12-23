package root

import (
	"encoding/json"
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
