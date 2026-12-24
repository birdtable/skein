package root

// The frame around every command: exit codes through cobra, the error page,
// bare skein, the --file every command shares, and each command's help.

import (
	"bytes"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	look "github.com/birdtable/go-console/ui"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// A command's exit code reaches the process through cobra's error, and any
// other error is cobra's own, bad usage: 64.
//
// What it costs when this fails: a refusal exits 0 and a script carries on, or
// every failure reads as the same 1.
func TestACommandsExitCodeIsTheProcesss(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{
		{nil, 0},
		{exitErr(0), 0},
		{exitErr(1), 1},
		{exitErr(3), 3},
		{errors.New("unknown flag: --nope"), ending.Code(ending.Usage)},
	} {
		if got := exitFor(c.err); got != c.want {
			t.Errorf("exitFor(%v) = %d, want %d", c.err, got, c.want)
		}
	}
	if exitErr(0) != nil {
		t.Error("exit 0 is an error")
	}
	if got := exitCode(2).Error(); got != "exit status 2" {
		t.Errorf("an exit code reads %q", got)
	}
}

// A command that printed its own diagnosis and chose its code is not answered
// with a second page. Any other error is one line off a terminal.
//
// What it costs when this fails: a refusal ends on "ERROR / exit status 1"
// under the sentence that already said what to do.
func TestTheErrorPageIsOnlyForAnErrorNobodyPrinted(t *testing.T) {
	var out bytes.Buffer
	if code := errorPage(&out, exitCode(4)); out.Len() != 0 || code != 4 {
		t.Errorf("a chosen exit code 4 ended %d and printed:\n%s", code, out.String())
	}
	if code := errorPage(&out, errors.New(`unknown command "sapwn" for "skein"`)); code != ending.Code(ending.Usage) {
		t.Errorf("a misread command line ends %d", code)
	}
	if got := out.String(); got != "error: unknown command \"sapwn\" for \"skein\"\n" {
		t.Errorf("off a terminal the error reads:\n%q", got)
	}
}

// Bare skein off a terminal prints its help, never a status.
//
// What it costs when this fails: `skein | head` reads the roster and the
// session records, or prints nothing a person can act on.
func TestBareSkeinOffATerminalIsItsHelp(t *testing.T) {
	r := newRoot("", "")
	var out bytes.Buffer
	r.SetOut(&out)
	r.SetArgs(nil)
	if err := r.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "An action acts; -n/--dry-run previews") || !strings.Contains(out.String(), names.Status) {
		t.Errorf("bare skein off a terminal printed:\n%s", out.String())
	}
	// the app's own words, which its frame holds in colour or in plain text
	for _, drawn := range []string{"\x1b", "[Fleets]", "All fleets", "Needs you", "↵"} {
		if strings.Contains(out.String(), drawn) {
			t.Errorf("bare skein off a terminal drew the app's screen, %q:\n%s", drawn, out.String())
		}
	}
	// it ends on skein's table of endings, the one docs/exit-codes.md is written from
	if !strings.Contains(strings.Join(strings.Fields(out.String()), " "), strings.Join(strings.Fields(ending.Summary()), " ")) {
		t.Errorf("help does not end on the table %q:\n%s", ending.Summary(), out.String())
	}
}

// Bare skein told a --fleet skein doesn't know is refused as a usage error that names it,
// and one told the retired --project as one that names --fleet, off a terminal and at one, and prints no help and opens no app.
//
// What it costs when this fails: a mistyped fleet ends 0 on the help, and a
// script takes it for an answer.
func TestBareSkeinRefusesAProjectItDoesNotKnow(t *testing.T) { //nolint:paralleltest // swaps the session's console
	for _, run := range []struct {
		flag, want string
		at         bool
	}{{"--project", "skein --project: now --fleet", false}, {"--project", "skein --project: now --fleet", true}, {"--fleet", "ghost: not a registered fleet", false}, {"--fleet", "ghost: not a registered fleet", true}} {
		at := run.at
		var out bytes.Buffer
		useConsole(t, cmd.NewConsole(look.On(look.Terminal{Interactive: at, Accessible: at}), look.In(strings.NewReader("")), look.Out(&out), look.Err(&out)))
		r := newRoot("", "")
		r.SetOut(&out)
		r.SetArgs([]string{run.flag, "ghost"})
		var code exitCode
		if err := r.Execute(); !errors.As(err, &code) || int(code) != ending.Code(ending.Usage) {
			t.Errorf("at a terminal %t, skein %s ghost ended %v, want %d:\n%s", at, run.flag, err, ending.Code(ending.Usage), out.String())
		}
		if s := out.String(); !strings.Contains(s, run.want) || strings.Contains(s, "An action acts; -n/--dry-run previews") {
			t.Errorf("at a terminal %t, skein %s ghost doesn't refuse ghost by name, or prints the help:\n%s", at, run.flag, s)
		}
	}
}

// Help lists what a person comes for, then this machine's, then what agents
// run, and never help.
func TestHelpListsWhatAPersonComesForFirst(t *testing.T) {
	var main, mac, agents []string
	for _, c := range newRoot("", "").Commands() {
		switch c.GroupID {
		case groupMain:
			main = append(main, c.Name())
		case groupMac:
			mac = append(mac, c.Name())
		case groupAgents:
			agents = append(agents, c.Name())
		}
		if c.Name() == "help" && !c.Hidden {
			t.Errorf("`%s` is listed in help", c.Name())
		}
	}
	wantMain := []string{names.Fleet, names.Team, names.Agent, names.Kind, names.Engine}
	wantMac := []string{names.Doctor, names.Prune, names.Data, names.Version, "completion"}
	wantAgents := []string{names.Job, names.Log, names.Warm, names.Assign} // warm and assign hidden
	if !sameSet(main, wantMain) || !sameSet(mac, wantMac) || !sameSet(agents, wantAgents) {
		t.Errorf("help lists %v, then %v, then %v", main, mac, agents)
	}
}

// What `skein --help` prints names every command a person can type that is not
// hidden, by the name at the start of its line: the list is what the tree
// holds, not a list kept beside it.
//
// What it costs when this fails: a command works and the help a person reads
// to find it never says so.
func TestRootHelpPrintsEveryCommandOfTheTree(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	r := newRoot("", "")
	var out bytes.Buffer
	r.SetOut(&out)
	r.SetArgs([]string{"--help"})
	if err := r.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Commands() {
		if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		if !regexp.MustCompile(`(?m)^\s+` + regexp.QuoteMeta(c.Name()) + `(\s|$)`).MatchString(out.String()) {
			t.Errorf("skein --help does not list %s:\n%s", c.Name(), out.String())
		}
	}
}

// A retired name is out of the help at every level, and there to refuse with.
//
// What it costs when this fails: help offers a name that only says to type
// another, or an old name is an unknown command.
func TestHelpHidesEveryRetiredName(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	hidden := map[string]bool{}
	for _, c := range newRoot("", "").Commands() {
		hidden[c.Name()] = c.Hidden
	}
	n := 0
	for _, r := range retired.All() {
		word, more, _ := strings.Cut(r.Old, " ")
		if r.Kind != retired.Command || word == names.Team || word == names.Hook {
			continue // a noun of today's, or a command: its old forms are refused after it
		}
		n++
		if off, ok := hidden[word]; !ok || !off {
			t.Errorf("skein %s %s: a command %v, hidden %v, want one that is hidden", word, more, ok, off)
		}
	}
	if n == 0 {
		t.Error("the table retires no command, so this checked nothing")
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

// Every command a person can see shows how it is typed in its own help.
//
// What it costs when this fails: a command whose help says what it does and
// never how to type it.
func TestEveryCommandShowsHowItIsTyped(t *testing.T) {
	var walk func(c *cobra.Command)
	seen := 0
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
				continue
			}
			seen++
			if strings.TrimSpace(sub.Short) == "" {
				t.Errorf("`%s` has no Short description", sub.CommandPath())
			}
			shown := false
			for _, line := range strings.Split(sub.Long, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), sub.CommandPath()) {
					shown = true
				}
			}
			if !shown {
				t.Errorf("`%s` does not show how it is typed", sub.CommandPath())
			}
			walk(sub)
		}
	}
	walk(newRoot("", ""))
	if seen == 0 {
		t.Fatal("walked no commands, so this proves nothing")
	}
}

// A command that acts does it when typed, and only --dry-run makes a run of
// it a dry one.
//
// What it costs when this fails: a person who asked what a command would do
// has it done, or one who typed it is shown a plan and nothing happens.
func TestOnlyDryRunMakesADryRun(t *testing.T) { //nolint:paralleltest // serial: it runs the tree on the one session
	was := cmd.Console().DryRun()
	t.Cleanup(func() { cmd.Console().SetDryRun(was) })
	for line, want := range map[string]bool{"": false, "--dry-run": true, "--apply": false} {
		saw := !want
		c := acts(&cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error {
			saw = cmd.Console().DryRun()
			return nil
		}})
		c.Flags().Bool(flagDryRun, false, "")
		c.SetArgs(strings.Fields(line))
		if err := c.Execute(); err != nil {
			t.Fatal(err)
		}
		if saw != want {
			t.Errorf("x %s: a dry run is %t, want %t", line, saw, want)
		}
	}
}

// --file defaults to skein.toml, and an empty one is the default too.
func TestTheFormationFileDefaultsToSkeinToml(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "skein.toml"},
		{[]string{"--file", "../fleet/skein.toml"}, "../fleet/skein.toml"},
		{[]string{"--file="}, "skein.toml"},
	} {
		r := newRoot("", "")
		var got string
		probe := &cobra.Command{Use: "probe", RunE: func(c *cobra.Command, _ []string) error {
			got = file(c)
			return nil
		}}
		r.AddCommand(probe)
		r.SetArgs(append([]string{"probe"}, c.args...))
		if err := r.Execute(); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%v: --file is %q, want %q", c.args, got, c.want)
		}
	}
}

// fang opens its help with a blank line, and the banner ends on one: the
// first write drops its own when the line above is already blank, once.
func TestTheBannerAndTheHelpHaveOneGap(t *testing.T) {
	cmd.Console().Log("") // the banner's closing blank line
	var out bytes.Buffer
	g := &oneGap{w: &out}
	for _, p := range []string{"\nUsage", "\nmore"} {
		n, err := g.Write([]byte(p))
		if err != nil || n != len(p) {
			t.Fatalf("wrote %d of %d: %v", n, len(p), err)
		}
	}
	if got := out.String(); got != "Usage\nmore" {
		t.Errorf("%q", got)
	}
}

// Every command and subcommand answers --help and -h with its own help, its
// examples among it, never the root's. The live matrix once read four
// subcommands as printing the root's; three were a shell that passed two
// words as one, and hook claude had no
// help of its own: claude was an argument of hook.
//
// What it costs when this fails: a person asking a subcommand how it is typed
// reads what skein is instead.
func TestEverySubcommandsHelpIsItsOwn(t *testing.T) {
	rootLong := strings.SplitN(newRoot("", "").Long, "\n", 2)[0]
	var paths [][]string
	var walk func(c *cobra.Command, path []string)
	walk = func(c *cobra.Command, path []string) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
				continue
			}
			p := append(slices.Clone(path), sub.Name())
			paths = append(paths, p)
			walk(sub, p)
		}
	}
	walk(newRoot("", ""), nil)
	hook, _, err := newRoot("", "").Find([]string{names.Hook}) // hidden, since a runtime types it, and its help still its own
	if err != nil {
		t.Fatal(err)
	}
	walk(hook, []string{names.Hook})
	for _, want := range [][]string{names.Argv(names.Show), names.Argv(names.KindShow), names.Argv(names.Up), {names.Hook, "claude"}} {
		if !slices.ContainsFunc(paths, func(p []string) bool { return slices.Equal(p, want) }) {
			t.Errorf("no `skein %s` to ask for help", strings.Join(want, " "))
		}
	}
	for _, p := range paths {
		for _, flag := range []string{"--help", "-h"} {
			r := newRoot("", "")
			var out bytes.Buffer
			r.SetOut(&out)
			r.SetArgs(append(slices.Clone(p), flag))
			if err := r.Execute(); err != nil {
				t.Errorf("skein %s %s: %v", strings.Join(p, " "), flag, err)
				continue
			}
			c, _, _ := r.Find(p)
			own := strings.SplitN(strings.TrimSpace(c.Long), "\n", 2)[0]
			got := out.String()
			if strings.Contains(got, rootLong) || !strings.Contains(got, own) || !strings.Contains(got, "skein "+strings.Join(p, " ")) {
				t.Errorf("skein %s %s printed another command's help:\n%s", strings.Join(p, " "), flag, got)
			}
		}
	}
}

// A mistyped command is offered the commands it is close to, not only those
// it begins.
//
// What it costs when this fails: `skein stauts` says only "unknown command",
// and "Did you mean" is there for a typed prefix alone.
func TestATypoIsOfferedTheCommandItIsCloseTo(t *testing.T) {
	r := newRoot("", "")
	for typed, want := range map[string]string{
		"agnet":  names.Agent,
		"stauts": names.Agent,
		"pln":    names.Up + " -n",
		"dcotor": names.Doctor,
	} {
		err := unknownCommand(r, []string{typed})
		if err == nil || !strings.Contains(err.Error(), "Did you mean") || !strings.Contains(err.Error(), want) {
			t.Errorf("skein %s: %v, want a suggestion of %s", typed, err, want)
		}
	}
}

// A short word is offered the commands it begins or begins like, one edit
// away or two, and not one that is as many edits away and nothing like it:
// data is two from sta. A word a command names as its own is offered it, and
// an empty word, as an unset variable gives, is offered none.
//
// What it costs when this fails: a typo of three letters is answered with
// commands that have nothing to do with it, or skein "" panics.
func TestAShortTypoIsOfferedNoCommandUnlikeIt(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	r := newRoot("", "")
	for typed, want := range map[string]string{
		"flee":   "Did you mean fleet?",
		"tsop":   "Did you mean agent stop or engine stop or fleet stop or job stop?",
		"dta":    "Did you mean data?",
		"roster": "Did you mean fleet check?",
	} {
		if err := unknownCommand(r, []string{typed}); err == nil || !strings.HasSuffix(err.Error(), ". "+want) {
			t.Errorf("skein %s: %v, want %q", typed, err, want)
		}
	}
	if err := unknownCommand(r, []string{""}); err == nil || strings.Contains(err.Error(), "Did you mean") {
		t.Errorf("skein \"\": %v, want it unknown, with no command offered", err)
	}
}

// up's help says what idle_timeout does now: asked, left off,
// closed once clean and pushed, and never an adopted agent; and neither help
// keeps the old loose promise of standing down "what is idle".
//
// What it costs when this fails: a person sets idle_timeout, starts the
// fleet, and cannot tell from the help what will be stood down, or when.
func TestUpsHelpSaysWhatAnIdleStandDownDoes(t *testing.T) {
	r := newRoot("", "")
	up, _, err := r.Find(names.Argv(names.Up))
	if err != nil {
		t.Fatal(err)
	}
	for where, text := range map[string]string{"skein --help": r.Long, "skein fleet start --help": up.Long + up.Short} {
		low := strings.ToLower(text)
		for _, claim := range []string{"stand down what is idle", "stands\ndown what has been idle", "idle past its timeout"} {
			if strings.Contains(low, claim) {
				t.Errorf("%s still says %q", where, claim)
			}
		}
	}
	for _, want := range []string{"idle_timeout", "left off", "imported", "R3"} {
		if !strings.Contains(up.Long, want) {
			t.Errorf("skein fleet start --help does not say %q of the idle stand-down:\n%s", want, up.Long)
		}
	}
}

// skein engine's line in help says it is skein's background service and runs
// while the agents do.
//
// What it costs when this fails: a person takes the Engine for something to
// run and watch themselves.
func TestTheEnginesHelpLine(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	engine, _, err := newRoot("", "").Find([]string{names.Engine})
	if err != nil {
		t.Fatal(err)
	}
	if want := "skein's background service; runs while your agents do"; engine.Short != want {
		t.Errorf("skein engine's help line is %q, want %q", engine.Short, want)
	}
}

// The line of every command that acts keeps every flag it was given, --file
// too, quoted as a shell reads it back, with --json, a dry run's form, left
// out.
//
// What it costs when this fails: the line a person copies does something
// else: a project named after the folder, an agent on no
// team, the roster in another file.
func TestEveryDryRunsLineKeepsItsFlags(t *testing.T) {
	// A root of its own for each: the persistent --file is one flag in
	// every command, and pflag marks it set once for all of them.
	var paths [][]string
	var walk func(*cobra.Command, []string)
	walk = func(c *cobra.Command, at []string) {
		for _, k := range c.Commands() {
			walk(k, append(append([]string(nil), at...), k.Name()))
		}
		if c.Flags().Lookup("apply") != nil {
			paths = append(paths, at)
		}
	}
	walk(newRoot("", ""), nil)
	if len(paths) < 10 {
		t.Errorf("%d commands act", len(paths))
	}
	for _, at := range paths {
		c, _, err := newRoot("", "").Find(at)
		if err != nil {
			t.Fatal(err)
		}
		args, want := []string{"--file", "it's me"}, []string{` --file 'it'\''s me' `}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			switch f.Name {
			case "apply", "help", "file":
				return
			case "json", "format":
				args = append(args, "--"+f.Name+"="+map[bool]string{true: "true", false: "x"}[f.Value.Type() == "bool"])
				return
			}
			switch f.Value.Type() {
			case "bool":
				args, want = append(args, "--"+f.Name), append(want, " --"+f.Name+" ")
			case "int", "float64", "duration":
				v := map[string]string{"int": "2", "float64": "0.5", "duration": "1m0s"}[f.Value.Type()]
				args, want = append(args, "--"+f.Name, v), append(want, " --"+f.Name+" "+v+" ")
			default:
				args, want = append(args, "--"+f.Name, "it's me"), append(want, " --"+f.Name+` 'it'\''s me' `)
			}
		})
		if err := c.ParseFlags(args); err != nil {
			t.Fatalf("%s %v: %v", c.CommandPath(), args, err)
		}
		got := typedLine(c, []string{"web"}) + " "
		if !strings.HasPrefix(got, c.CommandPath()+" web ") || strings.Contains(got, " --apply ") {
			t.Errorf("%s: %s", c.CommandPath(), got)
		}
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s's line lacks %q: %s", c.CommandPath(), w, got)
			}
		}
		if strings.Contains(got, "--json") || strings.Contains(got, "--format") {
			t.Errorf("%s's line keeps a dry run's form: %s", c.CommandPath(), got)
		}
	}
	if got := typedLine(newRoot("", ""), []string{"-x"}); got != "skein -- -x" {
		t.Errorf("an argument that reads as a flag: %s", got)
	}
}

// A command that refuses as not built says so first in its help, and in
// its one line, before what the design has it do.
//
// What it costs when this fails: `skein assign --help` describes what it
// would do, and every `skein assign` refuses.
func TestANotBuiltCommandsHelpSaysSoFirst(t *testing.T) {
	r := newRoot("", "")
	for _, at := range [][]string{{names.Assign}} {
		c, _, err := r.Find(at)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(c.Long, "Not built: it refuses") || !strings.HasSuffix(c.Short, "(not built)") {
			t.Errorf("%s --help:\n%s\n%s", c.CommandPath(), c.Short, c.Long)
		}
	}
}
