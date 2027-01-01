// Command gate is what skein's Taskfile cannot say in go-task's own shell
// it reads gate/members.yaml and the results each member leaves, and
// starts nothing. go-task runs the members; hatch judges each one's time
// against gate/budgets.yaml; this says, for a tier, which members ran, which
// failed, cheapest first, and which were skipped and why.
//
//	gate [-out <dir>] [-members <file>] <command> ...
//
//	reset                         empty the results folder for a run
//	skip <id> <goos> full|branch|push|proven|goproven  exit 0 (skip, and say why), 1 (run) or 2 (it could not say)
//	left <id> <kind>                     after a skip that failed: 0 (leave it out, and say so) or 1 (run)
//	judge <id>...                 each member's result; exit 1 on a red one, for a run of members alone
//	summary <tier> [<budgets>]    every member of the tier's result; exit 1 on a red; with budgets, say a tier over its row
//	slow <id>                     exit 0 when <id> is red or over its limit
//	start <id>                    note the second <id>'s command starts
//	started <id>                  print it, for hatch budget's --since
//	log <id>                      copy <id>'s output from stdin to stdout and <id>.log, reading how busy the CPUs are beside it
//	busy <id> <share>             forgive <id>'s overrun where more than <share> of the CPUs were busy while it ran
//	budget-rise <base> <head> <changes>  a limit that rose without its reason
//	golden-ticket <changes> <path>...    a command_parity golden that names no ticket
//	tempdirs <baseline> <path>...        a test file with more bare temp folder calls than its row, or fewer
//	tempdirs -write <baseline> <path>... the baseline counted again from the tree's test files
//	repotests <table> <path>...   the repo checks a push of those paths reads, a package and its -run pattern a line
//	new-tests [-race] [-part <k>/<n>] -timeout <d> <diff>  the tests a branch's git diff -U0 adds or changes, each package's run shuffled ten times
//	windows-tests -events <file> -packages <names> -limit <d> <list>  a go test for each row of <list>, or each package named; red on one with no result
//	r7list <roster>               write R7's list outside the tree and print its path
//	linktmp                       a folder reached through a link, outside the tree; print the link
//	linkdone <link>               remove the folder linktmp made for link, and nothing else
//	notices <dir> <target>... [--after=<file>]...  THIRD_PARTY_NOTICES from go-licenses' reports in <dir>, each file after
//	engine-table <engine> <lib>...  how many entries the table of addresses of a Linux skein-database holds, red near what a library it links reaches
//	engine-image <workflow>       the image the workflow names as its engine-image; red on none or two
//	carries <dist>                every archive and Linux package GoReleaser made carries skein-engine, skein-database and skein-hook, Linux's static
//	remove <path>...              each file removed; one that is not there is no error
//	mtime <unix> <path>...        each file at path, or under it, at that time; a path not there is passed over
//	head-check <agent> <pr> <head> <main> <tree>  the head check's line
//	freeze-check <heads> <run log|->...  a drain's heads without a green head check line at their commit
//	retry <package> <test> <output>      a known flake's one retry, alone (gate/flakes.yaml)
//	go [--results <dir> --tree <tree>] <go test arguments>
//	                                     the proof's go tier: go test -json, each red judged by retry's
//	                                     rule, its results kept as <dir>/<tree>.json
//	baseline <tree> --results <dir>      the tree's results file: 0 with its path, 1 none, 2 unreadable
//	compare <base.json> <head.json>      the tests red on head and not on base
//	differs <cached.json> <fresh.json>   the packages whose two results for a tree are not the same
//	lintdirs [-unlike <goos>] <pattern>...
//	                                     the packages among them that hold a Go file for GOOS and cgo as set,
//	                                     with -unlike only those whose files differ from <goos>'s
//	osreach                              "yes" when the git diff -U0 on stdin can move a Go file between systems' builds
//	oswords <folder>                     a Go file (the paths on stdin) that names what a system alone knows (gate/os-words.txt) beyond its row, held to the lists in <folder>, the merge base's
//	oswords -show                        every place a Go file does
//	oswords -write                       the two lists' counts written again from the tree
//	osfiles <exemptions> <goos>...       a Go file built on some of the systems and left out on others, with no row in <exemptions>
//
// -out is the results folder (default .tools/gate), -members the members file
// (default gate/members.yaml). Every member's result is <out>/<id>.rc, the
// command's exit, <out>/<id>.budget, hatch budget's lines and its exit, or
// <out>/<id>.skipped, the reason it did not run.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/machine"
)

func main() {
	machine.Wire()                                  // the config files' reader, as cmd/skein wires it (wire_dirs.go), for machine.toml's [push]
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) //nolint:forbidigo // the helper's one exit, and its two streams
}

// stateFolder is skein's state folder, read once from the helper's own
// environment as cmd/skein reads it, through internal/adapters/dirs.
func stateFolder() (string, error) {
	d, err := dirs.ReadHere(os.Getenv) //nolint:forbidigo // the helper's door: its environment, handed to the one reader of skein's folders
	return d.State, err
}

// lines writes to w until a write fails, and keeps that failure.
type lines struct {
	w   io.Writer
	err error
}

func (l *lines) f(format string, a ...any) {
	if l.err == nil {
		_, l.err = fmt.Fprintf(l.w, format, a...)
	}
}

// A cfg is where a run's files are.
type cfg struct{ out, members string }

// usage is run's refusal when it is given no command.
const usage = "usage: gate [-out <dir>] [-members <file>] reset|skip|judge|summary|slow|start|started|log|busy|remove|budget-rise|golden-ticket|tempdirs|repotests|r7list|linktmp|linkdone|notices|engine-image|engine-table|version|release-state|clear-none|rebatch|install|toolmod|tools|tell|stages|proof-mac|elapsed|head-check|freeze-check|retry|go|baseline|compare|differs|lintdirs|osfiles|osreach|oswords|new-tests|windows-tests ...\n"

func run(args []string, stdout, stderr io.Writer) int {
	o, e := &lines{w: stdout}, &lines{w: stderr}
	c, args := flags(args)
	if len(args) == 0 {
		e.f(usage)
		return 2
	}
	if cmd, ok := commands()[args[0]]; ok && cmd.ok(args[1:]) {
		return cmd.do(c, args[1:], o, e)
	}
	return more(c, args, o, e)
}

// flags is the run's cfg, from the -out and -members pairs that open args, and
// the args after them.
func flags(args []string) (cfg, []string) {
	c := cfg{out: ".tools/gate", members: "gate/members.yaml"}
	for len(args) >= 2 && (args[0] == "-out" || args[0] == "-members") {
		if args[0] == "-out" {
			c.out = args[1]
		} else {
			c.members = args[1]
		}
		args = args[2:]
	}
	return c, args
}

// A command is one of run's: whether rest is the shape it takes, and what it does.
type command struct {
	ok func(rest []string) bool
	do func(c cfg, rest []string, o, e *lines) int
}

// n is a command's shape check: exactly n arguments.
func n(want int) func([]string) bool { return func(r []string) bool { return len(r) == want } }

// atLeast is a command's shape check: n arguments or more.
func atLeast(want int) func([]string) bool { return func(r []string) bool { return len(r) >= want } }

// commands are run's commands by name; a name whose shape does not match goes to more.
func commands() map[string]command {
	return map[string]command{
		"reset": {n(0), func(c cfg, _ []string, _, e *lines) int { return reset(c.out, e) }},
		"skip": {skipShape, func(c cfg, r []string, o, e *lines) int {
			return skip(c, r[0], r[1], push{kind: r[2]}, o, e)
		}},
		"left":  {n(2), func(c cfg, r []string, o, e *lines) int { return left(c, r[0], r[1], o, e) }},
		"tell":  {n(1), func(c cfg, r []string, _, e *lines) int { return tell(c, r[0], e) }},
		"judge": {atLeast(1), func(c cfg, r []string, o, e *lines) int { return judge(c, r, o, e) }},
		"summary": {func(r []string) bool { return len(r) == 1 || len(r) == 2 }, func(c cfg, r []string, o, e *lines) int {
			code := summary(c, r[0], o, e)
			if len(r) == 2 {
				overrun(c, r[0], r[1], o, e)
			}
			return code
		}},
		"slow":    {n(1), func(c cfg, r []string, _, _ *lines) int { return slow(c.out, r[0]) }},
		"start":   {n(1), func(c cfg, r []string, _, e *lines) int { return start(c.out, r[0], e) }},
		"started": {n(1), func(c cfg, r []string, o, e *lines) int { return started(c.out, r[0], o, e) }},
		"log": {n(1), func(c cfg, r []string, o, e *lines) int {
			return logged(context.Background(), filepath.Join(c.out, r[0]), os.Stdin, load.Busy, o, e) //nolint:forbidigo // the command's own root, as more's
		}},
		"busy":          {n(2), func(c cfg, r []string, _, e *lines) int { return forgive(c, r[0], r[1], e) }},
		"budget-rise":   {n(3), func(_ cfg, r []string, o, e *lines) int { return budgetRise(r[0], r[1], r[2], o, e) }},
		"golden-ticket": {atLeast(1), func(_ cfg, r []string, o, _ *lines) int { return goldenTicket(r[0], r[1:], o) }},
		"tempdirs": {atLeast(1), func(_ cfg, r []string, o, e *lines) int {
			if r[0] == "-write" && len(r) > 1 {
				return tempdirsWrite(".", r[1], r[2:], o, e)
			}
			return tempdirs(".", r[0], r[1:], o, e)
		}},
		"oswords": {n(1), func(_ cfg, r []string, o, e *lines) int {
			if r[0] == "-show" || r[0] == osWriteMode {
				return oswords(".", "", r[0], os.Stdin, o, e)
			}
			return oswords(".", r[0], "", os.Stdin, o, e)
		}},
		"repotests": {atLeast(1), func(_ cfg, r []string, o, e *lines) int { return repotests(r[0], r[1:], o, e) }},
		"r7list":    {n(1), func(_ cfg, r []string, o, e *lines) int { return r7list(r[0], o, e) }},
		"linktmp":   {n(0), func(_ cfg, _ []string, o, e *lines) int { return linktmp(o, e) }},
		"linkdone":  {n(1), func(_ cfg, r []string, _, e *lines) int { return linkdone(r[0], e) }},
		"tools": {atLeast(2), func(_ cfg, r []string, _, e *lines) int {
			return tools(context.Background(), r[0], r[1:], e) //nolint:forbidigo // the command's own root, as more's
		}},
		"notices": {atLeast(2), func(_ cfg, r []string, o, e *lines) int {
			var targets, after []string
			for _, a := range r[1:] {
				if f, ok := strings.CutPrefix(a, "--after="); ok {
					after = append(after, f)
				} else {
					targets = append(targets, a)
				}
			}
			return notices(r[0], targets, after, "THIRD_PARTY_NOTICES", o, e)
		}},
		"carries":        {n(1), func(_ cfg, r []string, o, e *lines) int { return carries(r[0], o, e) }},
		"engine-image":   {n(1), func(_ cfg, r []string, o, e *lines) int { return engineImage(r[0], o, e) }},
		"engine-table":   {atLeast(2), func(_ cfg, r []string, o, e *lines) int { return engineTable(r[0], r[1:], o, e) }},
		"mtime":          {atLeast(2), func(_ cfg, r []string, o, e *lines) int { return mtime(r[0], r[1:], o, e) }},
		"stages":         {atLeast(1), func(c cfg, r []string, o, e *lines) int { return stages(c.out, r, o, e) }},
		"proof-mac":      {atLeast(3), func(c cfg, r []string, o, e *lines) int { return proofMac(c.out, r[0], r[1], r[2:], o, e) }},
		"elapsed":        {n(1), func(c cfg, r []string, o, e *lines) int { return elapsed(c.out, r[0], o, e) }},
		"version":        {n(1), func(_ cfg, r []string, o, _ *lines) int { return version(r[0], o) }},
		"release-state":  {n(1), func(_ cfg, r []string, o, e *lines) int { return releaseState(".", r[0], o, e) }},
		"clear-none":     {n(0), func(_ cfg, _ []string, _, e *lines) int { return clearNone(".", e) }},
		"merge-subjects": {n(0), func(_ cfg, _ []string, o, e *lines) int { return mergeSubjects(os.Stdin, o, e) }},
		"osreach":        {n(0), func(_ cfg, _ []string, o, _ *lines) int { return osreach(os.Stdin, o) }},
		"rebatch":        {atLeast(1), func(_ cfg, r []string, o, e *lines) int { return rebatch(".", r[0], os.Stdin, r[1:], o, e) }},
		"toolmod":        {n(1), func(_ cfg, r []string, o, e *lines) int { return toolmod(r[0], o, e) }},
		"remove":         {atLeast(1), func(_ cfg, r []string, _, e *lines) int { return remove(r, e) }},
		"install":        {n(2), func(_ cfg, r []string, o, e *lines) int { return install(r[0], r[1], o, e) }},
		"freeze-check":   {atLeast(1), func(_ cfg, r []string, o, e *lines) int { return freezeCheck(r[0], r[1:], o, e) }},
		"windows-tests": {atLeast(0), func(_ cfg, r []string, o, e *lines) int {
			ctx := context.Background() //nolint:forbidigo // the command's own root, as more's
			return windowsTestsArgs(ctx, r, goTestAppend, o, e)
		}},
		"head-check": {n(5), func(c cfg, r []string, o, e *lines) int {
			return headCheck(c.out, head{agent: r[0], pr: r[1], commit: r[2], main: r[3], tree: r[4]}, o, e)
		}},
	}
}

// skipShape is skip's: a tier, a member and the push's kind.
func skipShape(r []string) bool {
	return len(r) == 3 && slices.Contains([]string{"full", "branch", hookPush, "proven", "goproven"}, r[2])
}

// slow is 0 when member's result is red or over its budget, else 1.
func slow(out, member string) int {
	if r := resultOf(out, member); r.red || r.over {
		return 0
	}
	return 1
}

// more is the commands run's switch leaves: a known flake's retry, the go tier and its
// baselines, or a usage refusal.
func more(c cfg, args []string, o, e *lines) int {
	ctx := context.Background() //nolint:forbidigo // the command's own root: nothing above it holds a context
	if len(args) > 1 && args[0] == "go" {
		return goTest(ctx, args[1:], o, e)
	}
	if len(args) > 0 && args[0] == "new-tests" {
		return newTests(ctx, c.out, args[1:], testDoors{goTestStream, hereLive}, o, e)
	}
	if len(args) == 4 && args[0] == "baseline" && args[2] == "--results" {
		return baseline(args[1], args[3], o, e)
	}
	if len(args) > 2 && args[0] == "osfiles" {
		wd, err := os.Getwd()
		if err != nil {
			e.f("gate osfiles: %v\n", err)
			return 1
		}
		return osfiles(wd, goListFor, args[1], args[2:], o, e)
	}
	if len(args) > 3 && args[0] == "lintdirs" && args[1] == "-unlike" {
		return lintdirsUnlike(goListUnder, args[2], args[3:], o, e)
	}
	if len(args) > 1 && args[0] == "lintdirs" {
		return lintdirs(goList, args[1:], o, e)
	}
	if len(args) == 3 && args[0] == "compare" {
		return compare(args[1], args[2], o, e)
	}
	if len(args) == 3 && args[0] == "differs" {
		return differs(args[1], args[2], o, e)
	}
	if len(args) == 4 && args[0] == "retry" {
		return retry(flakesFile, red{pkg: args[1], test: args[2], output: args[3]}, func(pkg, test string) (string, error) {
			return rerunAlone(ctx, pkg, test)
		}, o, e)
	}
	e.f("gate: %q is not a command with those arguments\n", args)
	return 2
}
