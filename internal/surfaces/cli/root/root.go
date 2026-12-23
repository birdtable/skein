// Package root is the command tree. go-console's Execute runs it:
// the streams plain where they take no colour, the help's colours from
// skein's theme. What stays skein's is the exit codes through cobra, the
// banner, the help's page (fang's layout, its help command hidden), the error
// page, and what a command that acts does with --dry-run and its question.
package root

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"

	look "github.com/birdtable/go-console/ui"
	"github.com/birdtable/go-shell/shell"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// exitCode carries a command's exit status out through cobra, which deals in
// errors. errorPage swallows it so it never renders as a message.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func exitErr(code int) error {
	if code == 0 {
		return nil
	}
	return exitCode(code)
}

// withDirs runs a command with skein's folders, the one read of them its run
// makes (readOnce), and ends as that read did where it failed.
func withDirs(run func(d paths.Dirs) int) error {
	d, code := cmd.ReadFolders()
	if code != 0 {
		return exitErr(code)
	}
	return exitErr(run(d))
}

// exitFor is the process's exit code. Every command returns its own through
// exitCode, so any other error is cobra's: an unknown command, a flag or an
// argument, which is bad usage.
func exitFor(err error) int {
	if err == nil {
		return 0
	}
	var ec exitCode
	if errors.As(err, &ec) {
		return int(ec)
	}
	return ending.Code(ending.Usage)
}

// unknownCommand is the root's Args: a word that is no command is a typo,
// answered with the commands it is close to (closeTo). Prefix matching stays
// off, so a near word is only ever suggested, never run. cobra's
// SuggestionsFor reads an unset SuggestionsMinimumDistance as 0, no edit at
// all, so the root sets its own.
func unknownCommand(c *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	msg := fmt.Sprintf("unknown command %q for %q", args[0], c.CommandPath())
	s := closeTo(c, args[0])
	if len(s) == 0 && !c.HasParent() {
		s = elsewhere(c, args[0])
	}
	if len(s) > 0 {
		msg += ". Did you mean " + strings.Join(s, " or ") + "?"
	}
	return errors.New(msg)
}

// closeTo is c's commands typed may stand for: cobra's, which are two edits
// away at most whatever the word's length, less those that neither begin as
// typed does nor are near it as skein's other typos are (nearest.Name), which
// takes one edit for a short word. A command that names typed as its own
// (SuggestFor) stays. An empty word stands for none.
func closeTo(c *cobra.Command, typed string) []string {
	if typed == "" { // cobra has every command begin with it
		return nil
	}
	return slices.DeleteFunc(c.SuggestionsFor(typed), func(name string) bool {
		if strings.EqualFold(name[:1], typed[:1]) || nearest.Name(strings.ToLower(typed), []string{name}) != "" {
			return false
		}
		return !slices.ContainsFunc(c.Commands(), func(s *cobra.Command) bool {
			return s.Name() == name && slices.ContainsFunc(s.SuggestFor, func(own string) bool { return strings.EqualFold(own, typed) })
		})
	})
}

// elsewhere is what typed may stand for where root has no command near it: a
// noun's verb typed without its noun, and today's form of an old name typed
// wrong.
func elsewhere(root *cobra.Command, typed string) []string {
	if typed == "" {
		return nil
	}
	near := func(name string) bool {
		return name == strings.ToLower(typed) || nearest.Name(strings.ToLower(typed), []string{name}) != ""
	}
	var out []string
	for _, noun := range root.Commands() {
		for _, verb := range noun.Commands() {
			if noun.IsAvailableCommand() && verb.IsAvailableCommand() && (near(verb.Name()) || slices.Contains(verb.SuggestFor, strings.ToLower(typed))) {
				out = append(out, pathOf(verb))
			}
		}
	}
	for _, r := range retired.All() {
		if r.Kind == retired.Command && r.New != "" && near(r.Old) {
			out = append(out, r.New)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// terminal is what the process's streams can do, read once a run: a test
// of a picture swaps it for a painted one at the picture's width.
// The ground is asked of the terminal by skein's look (ui.DarkGround), which
// go-console's Detect leaves to its caller since asking writes to it.
var terminal = func() look.Terminal { //nolint:gochecknoglobals // a test's seam
	t := look.Detect(os.Stdin, os.Stdout, os.Stderr, os.Environ(), colourEnv()) //nolint:forbidigo // the entry point hands the process's streams and environment to go-console, once a run
	t.Dark = ui.DarkGround(t.Interactive, os.Stdin, os.Stdout)                  //nolint:forbidigo // as above: the ground of the process's own terminal
	return t
}

// session is skein's session on t, its changes told to the run log while
// one is open: what Execute hands cmd.SetConsole, and the root's tests too.
func session(t look.Terminal) *look.Session {
	return cmd.NewConsole(look.On(t), look.OnChange(func(line string) {
		if onChange != nil {
			onChange(line)
		}
	}))
}

// Execute runs the tree and returns the process exit code.
func Execute(stamped, commit string) int {
	if os.Getenv("CI") != "" && os.Getenv("NO_COLOR") == "" {
		_ = os.Setenv("NO_COLOR", "1") //nolint:errcheck // colour is a nicety
	}
	// the session every command prints through, made once before any runs
	// (cmd.SetConsole's one writer here), its changes told to the run log
	args := os.Args[1:]
	first := readEarly(args)
	t := first.on(terminal())
	cmd.SetConsole(session(t))
	cmd.Lines = func(string) *look.Session { return session(t) } // a round's, told to the run log as the run's own
	ui.Run.Quiet, ui.Run.NoInput, ui.Run.NoColour, ui.Run.DryRun = first.quiet, false, first.noColour || first.plain, false
	runcost.Debug(first.debug)
	ui.Fresh()
	answering = asking{}
	// with the trace on, the command's whole time is its last line: what the
	// lines above it leave of it is work no line times
	total := runcost.Trace("command " + strings.Join(args[:min(len(args), 1)], " "))
	cmd.SetBuild(stamped, commit)
	tree := newRoot(stamped, commit)
	// --version is version's: a script checking an install runs it, and
	// go-console's own flag is off.
	if first.version {
		args = first.versionArgs()
		tree.SetArgs(args)
	}
	if line := cmd.Build(stamped, commit).String(); wantsBanner(tree, args) && !first.quiet && !cmd.Arrive(line) && !wantsHelp(tree, args) && len(args) > 0 {
		cmd.Console().Log("%s", cmd.Console().Bold(names.Tool+"  "+line))
	}
	if first.json {
		refuseGroupJSON(tree, args)
	}
	// help opens with a gap of its own, and the banner ends on one.
	tree.SetOut(&oneGap{w: os.Stdout})
	// skein's folders, read once for the run: the journal and the command
	// take the same read
	defer readOnce()()
	endWarnings := ui.FoldWarnings()
	j := openJournal(os.Args) // the run log, of a run that changes something
	answered := false
	err := look.Execute(context.Background(), tree, cmd.Console(), cmd.Brand(), //nolint:forbidigo // the entry point: the run's context starts here, as it did under fang
		look.WithoutVersionFlag(),
		// help stays fang's page, as skein drew it: go-console's lists its
		// own help command under a second "commands" heading and pads the
		// usage block twice. The tree's help flag, help command and
		// completion command are its own (newRoot), so they stand.
		look.WithoutBuiltins(),
		look.WithErrorHandler(func(w io.Writer, err error) (int, bool) {
			answered = true
			return errorPage(w, err), true
		}),
	)
	code := exitFor(err)
	if err != nil && !answered {
		// go-console answers a command's panic itself, as failed, and an
		// error of its own before anything ran (a flag of its name defined
		// twice): neither is a command line misread
		code = ending.Code(ending.Failed)
	}
	if ran := new(exitCode); answered && !answering.on && !errors.As(err, ran) {
		answering = misread(tree, args)
	}
	endWarnings()
	sayAnswer(code)
	sayReason(code)
	j.finish(code)
	total()
	return code
}

// keepInterrupt gives Ctrl-C and SIGTERM back their default, which ends the
// process, as they had under fang. go-console's Execute listens for both, to
// cancel the context its commands get, and so would keep a command that
// never reads that context running past a Ctrl-C. A command that wants the
// signal (view, run --wait, job) asks for it itself, after this.
// Reset names no signal: go-console's two are the only ones registered by
// then, and naming SIGTERM would take syscall, which no folder imports.
func keepInterrupt() { signal.Reset() }

// wantsBanner is the hello: help, a run with no command where that prints it,
// and fleet init draw the banner (version draws its own). Bare skein at a
// terminal draws none: it opens the app, and nothing stands before its frame.
// Every other command's answer comes
// first: one that keeps running (view, run --wait, tui, wait)
// opens with its own line (runningLine, in internal/cli/cmd), an everyday
// one with nothing, and what a program reads (--json, the hook, job,
// completion) and an error page with nothing either.
func wantsBanner(tree *cobra.Command, args []string) bool {
	if len(args) > 0 && slices.Contains([]string{nameCompletion, cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd}, args[0]) {
		return false
	}
	if len(args) == 0 {
		return !cmd.CanAsk()
	}
	if wantsHelp(tree, args) {
		return true
	}
	c, rest, err := tree.Find(args)
	if err != nil || pathOf(c) != names.Init {
		return false
	}
	for _, a := range rest {
		if a == "--" {
			break
		}
		// --format names a --json shape and implies it.
		if a == "--json" || strings.HasPrefix(a, "--json=") || a == "--format" || strings.HasPrefix(a, "--format=") {
			return false
		}
	}
	return true
}

// wantsHelp is a run that prints help: --help or -h before any --, or the
// help command.
func wantsHelp(tree *cobra.Command, args []string) bool {
	if len(args) > 0 && args[0] == nameHelp {
		return true
	}
	c, rest, err := tree.Find(args)
	if err == nil && c.Hidden {
		return false
	}
	for _, a := range rest {
		switch a {
		case "--":
			return false
		case "--help", "-h":
			return true
		}
	}
	return false
}

// oneGap drops the empty line fang opens its help with when the line above
// is already empty, so the banner and the help have one gap between them.
type oneGap struct {
	w       io.Writer
	started bool
}

func (g *oneGap) Write(p []byte) (int, error) {
	if !g.started {
		g.started = true
		if len(p) > 0 && p[0] == '\n' && cmd.Console().EndsBlank() {
			n, err := g.w.Write(p[1:])
			return n + 1, err
		}
	}
	return g.w.Write(p)
}

// errorPage answers the error a run ended on, and gives its exit code. A
// command that printed its own diagnosis and chose its code is not answered
// with a second one; anything else is a command line cobra could not read,
// answered with skein's page (ui.ErrorPage) and the usage code.
func errorPage(w io.Writer, err error) int {
	var ec exitCode
	if errors.As(err, &ec) {
		return int(ec)
	}
	ui.ErrorPage(w, err, cmd.Console().Terminal())
	return ending.Code(ending.Usage)
}

// exitLine is help's last line: skein's table of endings, code by code, as
// docs/exit-codes.md has it in full.
func exitLine() string { return "Exit codes, docs/exit-codes.md:\n" + ending.Summary() }

// The groups help lists: what a person comes for, then the rest.
const (
	groupMain   = "main"
	groupMac    = "mac"
	groupAgents = "agents"
)

func newRoot(version, commit string) *cobra.Command {
	root := &cobra.Command{
		Use:   names.Tool,
		Short: "Agents that fly in formation: a fleet's AI coding agents declared in a roster, started from it and kept to it",
		Long: names.Expand(`A fleet writes its agents down once, in skein.toml: each one's name, role,
team, repo, model and first prompt. skein compares that roster with what runs
and closes the gap through a launcher: tmux, Superset or Orca. Status is read
from Claude Code's own session records, whichever launcher started a session.

A command does what it says when you type it, and with --dry-run it says what
it would do and changes nothing. At a terminal skein on its own opens the app.

  skein {init}            a starter skein.toml for one builder
  skein {check}           check the roster is one clean tree
  skein {status}                 every agent and its state
  skein {up}           start what is missing or crashed

`) + verbsMark + "\n\n" + renamedBlock() + "\n\n" + exitLine(),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          unknownCommand,
		// Two edits: a swapped pair (stauts) or a dropped letter (pln).
		SuggestionsMinimumDistance: 2,
	}
	// At a terminal, open the app on every fleet skein knows, this
	// folder's selected. Anywhere else, print the help, because a pipe
	// waiting on a keypress is a hang.
	root.RunE = func(c *cobra.Command, _ []string) error {
		if !cmd.CanAsk() {
			// the help alone, exit 0: no fleet or count a script could
			// take for an answer
			return c.Help()
		}
		// this folder's fleet is the roster named, or the one here or in a
		// folder above: never the only one registered, which is not this
		// folder's
		here := ""
		d, _ := cmd.FoldersOrUnread() // unread, the walk up stops at no home
		if rosterFile == rosterAsk.File || rosterFile == cmd.RosterHere(d, rosterAsk.File) || c.Flags().Changed(flagFleet) {
			here = rosterFile
		}
		return exitErr(cmd.App(here, commandList(c.Root())))
	}
	// Before any command reads or writes: the hook is the runtime's, and
	// answers root itself (cmd.Hook).
	root.PersistentPreRunE = func(c *cobra.Command, args []string) error {
		keepInterrupt()
		if isUnder(c, names.Hook) {
			if is(c, flagDryRun) {
				return errors.New("the hook has no dry run: it records and answers the event it is given. Leave --dry-run out")
			}
			if is(c, flagJSON) {
				return refuseJSON(c)
			}
			return nil
		}
		if code := cmd.RefuseRoot(); code != 0 {
			return exitErr(code)
		}
		if err := refuseFlags(c); err != nil {
			return err
		}
		if err := checkGlobals(c, args); err != nil {
			return err
		}
		if c == root && !cmd.CanAsk() && !c.Flags().Changed(flagFleet) {
			// bare skein off a terminal prints its help and reads no
			// roster: no "project x, the only one registered" a script
			// could take for an answer. A --fleet named is
			// still looked up, so one skein doesn't know is refused.
			return nil
		}
		if c == root && !c.Flags().Changed(flagFleet) {
			// the app, whose frame waits for no read: the list of fleets,
			// which finding a roster reads, comes in behind it
			return hereAlone(c)
		}
		return resolveRoster(c)
	}
	root.AddGroup(&cobra.Group{ID: groupMain, Title: "commands"},
		&cobra.Group{ID: groupMac, Title: "this computer"}, &cobra.Group{ID: groupAgents, Title: "for agents"})
	globalFlags(root)
	addCommands(root, version, commit)
	wireAgentNames(root)
	wireAgentJSON(root)
	wireRunJSON(root)
	// The help flag, the help command and completion are the tree's own, made
	// here before Execute's WithoutBuiltins turns cobra's off: the help
	// command hidden, completion shown with what is this machine's.
	root.InitDefaultHelpFlag()
	root.InitDefaultCompletionCmd()
	root.InitDefaultHelpCmd()
	for _, c := range root.Commands() {
		switch c.Name() {
		case nameHelp:
			c.Hidden = true
		case nameCompletion:
			c.GroupID = groupMac
		}
	}
	root.Long = strings.Replace(root.Long, verbsMark, verbsBlock(root), 1)
	return root
}

// The marks a command that changes something carries: that it acts, and that
// it asks before it does.
const (
	annotationActs = "skein.acts"
	annotationAsks = "skein.asks"
)

// flagApply is the flag 0.6 retires: a command acts without it.
const flagApply = "apply"

// acts marks c as a command that changes something: it does it when typed,
// and under --dry-run says what it would do and changes nothing (R1). A person's
// --apply is taken and said to do nothing, until v0.7.
func acts(c *cobra.Command) *cobra.Command {
	marked(c, annotationActs)
	c.Flags().Bool(flagApply, false, "Not needed: the command acts without it")
	_ = c.Flags().MarkHidden(flagApply) //nolint:errcheck // it is defined on the line above
	run := c.RunE
	c.RunE = func(c *cobra.Command, a []string) error {
		dry := is(c, flagDryRun)
		cmd.Console().SetDryRun(dry) // the session outlives a run in the tests
		cmd.Typed = typedLine(c, a)
		if is(c, flagApply) && !byAgent() {
			_, errOut := cmd.Console().Passthrough()
			_, _ = fmt.Fprintln(errOut, "--apply isn't needed: skein acts without it. From v0.7 it's refused.") //nolint:errcheck // a stderr that fails has no one to tell
		}
		// a question under --quiet is still asked, over its plan
		unasked := c.Annotations[annotationAsks] != "" && !is(c, flagYes)
		return quietly(!dry && !unasked, func() error { return run(c, a) })
	}
	return c
}

// asks is acts for a command that asks before it acts, question made of its
// arguments: --yes answers in advance, and a --dry-run asks nothing.
func asks(c *cobra.Command, question func(a []string) cmd.Question) *cobra.Command {
	marked(c, annotationAsks)
	run := c.RunE
	c.RunE = func(c *cobra.Command, a []string) error {
		if is(c, flagDryRun) {
			return run(c, a)
		}
		return exitErr(cmd.AskFirst(question(a), is(c, flagYes), func() int { return exitFor(run(c, a)) }))
	}
	return acts(c)
}

// marked gives c the annotation name.
func marked(c *cobra.Command, name string) {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[name] = given
}

// answer sets each flag a wizard asked for, as name and value, so the run
// takes them as if typed.
// false is a value the flag refuses, which the wizard's own check let by.
func answer(c *cobra.Command, set [][2]string) bool {
	for _, kv := range set {
		if err := c.Flags().Set(kv[0], kv[1]); err != nil {
			ui.Die("--%s %s: %v", kv[0], kv[1], err)
			return false
		}
	}
	cmd.Typed = typedLine(c, c.Flags().Args())
	return true
}

// typedLine is the line that does what c was asked, as it was typed: its
// arguments and every flag it was given. --json and --format are a program's
// forms, and under --dry-run it would not act, so they are left out, and so is
// --apply but for an agent (unsaid).
// An argument that begins with a dash goes after --, as it must have come.
// An argument no shell line carries, a newline or a rune that does not show,
// is said in words with the argv as Go quotes it, never as a line.
func typedLine(c *cobra.Command, args []string) string {
	words := append([]string{c.Root().Name()}, typedArgs(c, args)...)
	line, err := shell.Quote(shell.POSIX, words)
	if err != nil {
		return fmt.Sprintf("run %q (no line to paste: %v)", words, err)
	}
	return line
}

// typedArgs is typedLine as the argv under the root.
func typedArgs(c *cobra.Command, args []string) []string {
	words, dash := strings.Fields(c.CommandPath())[1:], false
	for _, a := range args {
		dash = dash || strings.HasPrefix(a, "-")
	}
	if !dash {
		words = append(words, args...)
	}
	c.Flags().Visit(func(f *pflag.Flag) {
		switch f.Name {
		case flagJSON, "format", flagDryRun:
			return
		case flagApply:
			if !byAgent() { // a person's line needs none, and an agent's is refused without
				return
			}
		}
		if s, ok := f.Value.(pflag.SliceValue); ok {
			for _, v := range s.GetSlice() {
				words = append(words, "--"+f.Name, v)
			}
			return
		}
		switch v := f.Value.String(); {
		case f.Value.Type() == "bool" && v == given:
			words = append(words, "--"+f.Name)
		case f.Value.Type() == "bool":
			words = append(words, "--"+f.Name+"="+v)
		default:
			words = append(words, "--"+f.Name, v)
		}
	})
	if dash { // an argument that reads as a flag goes after --
		words = append(append(words, "--"), args...)
	}
	return words
}

// The roster the command in hand runs on, resolved once before it runs.
var rosterFile string

// rosterAsk is what the command was told, and picked whether file has asked.
var (
	rosterAsk cmd.RosterAsk
	picked    bool
)

// countRows is how many rows the count line took (answerFirst).
var countRows int //nolint:gochecknoglobals // one run's, as rosterAsk is

// resolveRoster sets rosterFile for c, by ResolveRoster's order.
func resolveRoster(c *cobra.Command) error {
	file, err := c.Flags().GetString("file")
	if err != nil || file == "" {
		file = rosterName
	}
	rosterAsk = cmd.RosterAsk{File: file, FileSet: c.Flags().Changed("file"), Project: fleetNamed(c), Spare: rosterless(c)}
	if !rosterAsk.FileSet && rosterAsk.Project == "" && !rosterAsk.Spare && personsProject() {
		if n, ok := retired.Find(retired.Env, "SKEIN_PROJECT"); ok {
			return refuseName(n, pathOf(c), asksJSON(c))
		}
	}
	picked, countRows = false, 0
	d, _ := cmd.FoldersOrUnread() // unread, so is the registry, and ResolveRoster says what that stops
	if waitsForRestart(c) {
		// the registry that names the command's fleet is the Engine's, unread while it restarts
		if code := cmd.OutwaitsRestart(c.Context(), d.State); code != 0 {
			return exitErr(code)
		}
	}
	f, code := cmd.ResolveRoster(d, rosterAsk)
	if code != 0 {
		return exitErr(code)
	}
	rosterFile = f
	answerFirst(c, d)
	return nil
}

// hereAlone sets rosterFile to the roster --file names, or this folder's or the
// first above it, with no list of fleets read: none where a variable names
// another.
func hereAlone(c *cobra.Command) error {
	file, err := c.Flags().GetString("file")
	if err != nil {
		return err
	}
	rosterAsk = cmd.RosterAsk{File: cmp.Or(file, rosterName), FileSet: c.Flags().Changed("file"), Spare: true}
	rosterFile, picked, countRows = "", false, 0
	if rosterAsk.FileSet || !cmd.RosterFromVariable() {
		d, _ := cmd.FoldersOrUnread() // unread, so is the home folder, where the look above this one stops
		rosterFile = cmp.Or(cmd.RosterHere(d, rosterAsk.File), rosterAsk.File)
	}
	return nil
}

// answerFirst prints the count line of the fleet c acts on, before c's own
// first word (cmd.AnswerFirst): not for a command on no fleet, one that
// scripts and programs call, or one a program or --quiet reads.
func answerFirst(c *cobra.Command, d paths.Dirs) {
	if rosterAsk.Spare || hiddenAt(c) || forProgram(c) || ui.Run.Quiet {
		return
	}
	countRows += cmd.AnswerFirst(c.Context(), d, rosterAsk, rosterFile)
}

// forProgram is a run whose output a program reads: --json or --format, and the
// agents' list with --plain, which is one line an agent.
func forProgram(c *cobra.Command) bool {
	if at := pathOf(c); is(c, flagPlain) && (at == names.Agent || at == names.Agent+" "+names.List) {
		return true
	}
	for _, name := range []string{flagJSON, "format"} {
		if f := c.Flags().Lookup(name); f != nil && f.Changed {
			return true
		}
	}
	return false
}

// hiddenAt is whether c or a command it is under is out of the help.
func hiddenAt(c *cobra.Command) bool {
	for ; c != nil; c = c.Parent() {
		if c.Hidden {
			return true
		}
	}
	return false
}

// waitsForRestart is whether c acts, dry run or not, and so waits for an
// Engine that is being restarted. The Engine's own commands don't: one of
// them is what brings it back.
func waitsForRestart(c *cobra.Command) bool {
	return c.Annotations[annotationActs] != "" && !isUnder(c, names.Engine)
}

// rosterless is whether c runs on no roster, so a registry that can't be
// read is nothing to it: the Engine's commands, which mend that, and those
// of the machine. A command not named here stops.
func rosterless(c *cobra.Command) bool {
	if c == c.Root() {
		return true // the help, or the app, which opens on every fleet
	}
	given := func(flag string) bool { f := c.Flags().Lookup(flag); return f != nil && f.Changed }
	switch path := pathOf(c); path {
	case names.Init, names.Forget, names.Fleet, names.Fleets, names.Forge, names.Confine, names.Backup, names.Data, names.Version, nameHelp, nameCompletion:
		return true
	case names.Restore:
		return given("machine-db") || given(flagFleet)
	case names.Export:
		return given(flagFleet)
	case names.Proven:
		return given("hosted") || given("tier")
	case names.Agent, names.Agent + " " + names.List:
		return given(flagAllFleets)
	}
	return isUnder(c, names.Engine) || isUnder(c, names.Job) || isUnder(c, nameCompletion)
}

// file is the roster every command shares: --file, --fleet and the rest of
// ResolveRoster's order.
//
// A command that reaches for the roster when none is named and several are
// registered asks which, once, on a terminal; the commands that never
// reach for it never ask.
func file(c *cobra.Command) string {
	if !picked && rosterFile == rosterAsk.File { // else something named it already
		picked = true
		ask := rosterAsk
		ask.Pick, ask.Spare = true, true // what an unread registry stops, it stopped as c was resolved
		d, _ := cmd.FoldersOrUnread()
		if f, code := cmd.ResolveRoster(d, ask); code == 0 && f != rosterFile {
			rosterFile = f
			answerFirst(c, d) // a fleet picked just now had no line yet
		}
	}
	if rosterFile == "" {
		return rosterName
	}
	return rosterFile
}
