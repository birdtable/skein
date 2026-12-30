package acceptance

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// firstHalfCommands are the commands whose every flag a row names, each by all that is typed for it:
// the ones that change what runs, and the root's own flags beside them, and prune, which deletes, and
// fleet history, log, warm, data and engine profile, which came after the pending list closed and so are owed their rows,
// as are the lists of agent, team and kind, agent update and team show, which help shows since.
var firstHalfCommands = []string{"fleet init", "fleet start", "fleet stop", "fleet history", "agent start", "agent run", "agent stop", "agent pause", "agent send", "agent attach", "agent list", "agent update", "team list", "team show", "kind list", "assign", "prune", "log", "warm", "data", "engine profile"} //nolint:gochecknoglobals // a fixed list the tests read

// pendingFlagCommands are the second-half commands, whose flags no row is owed: a command
// leaves this list once its rows are held, and the list only shrinks (pendingAtV06 is where it began).
var pendingFlagCommands = slices.Clone(pendingAtV06) //nolint:gochecknoglobals // a fixed list the tests read

// pendingRowsAllowed are the pending commands that hold rows already
// (readsFlagRows, and doctor's --capacity), and stay pending until every flag of theirs is held: a list
// that only shrinks. Another pending command that gains a row is told to leave the pending list.
var pendingRowsAllowed = []string{"agent", "agent show", "agent diff", "doctor", "fleet check", "fleet report", "fleet show", "fleet usage", "hook", "version"} //nolint:gochecknoglobals // a fixed list the tests read

// pendingAtV06 is the pending list as it began, by the names 0.6 gave: a command may leave it, and none
// may join. The verbs under a noun are named one by one since then, so log now and job's are in it,
// whose flags the list by first word never read.
var pendingAtV06 = []string{ //nolint:gochecknoglobals // a fixed list the tests read
	"agent", "agent add", "agent brief", "agent diff", "agent import", "agent remove", "agent rename", "agent show",
	"fleet", "fleet check", "fleet list", "fleet remove", "fleet report", "fleet show", "fleet usage",
	"team", "team update", "kind", "kind show", "data backup", "data export", "data restore",
	"engine", "engine disable", "engine enable", "engine logs", "engine restart", "engine start", "engine status", "engine stop",
	"job", "job history", "job stop", "job wait", "log now", "doctor", "hook", "proven", "version",
}

// commandOf is the command args run, by all that is typed for it: a noun and its verb, or one word.
func commandOf(args []string) string {
	if len(args) > 1 {
		if two := args[0] + " " + args[1]; slices.Contains(firstHalfCommands, two) || slices.Contains(pendingAtV06, two) {
			return two
		}
	}
	return args[0]
}

// helpCommands are the commands skein's help lists: those of skein --help, under their groups,
// and the verbs each of them lists in its own.
func helpCommands(t *testing.T) []string {
	t.Helper()
	listed := func(args ...string) []string {
		r := clitest.Run(t, nil, append(args, "--help")...)
		if r.Code != 0 {
			t.Fatalf("skein %v --help: exit %d:\n%s", args, r.Code, r.Out())
		}
		var out []string
		for _, c := range subcommands(r.Stdout) {
			out = append(out, c[0])
		}
		return out
	}
	var out []string
	for _, noun := range listed() {
		out = append(out, noun)
		for _, verb := range listed(noun) {
			out = append(out, noun+" "+verb)
		}
	}
	slices.Sort(out)
	return out
}

// The pending list names exactly the second-half commands: every command skein's help
// lists is a first-half one, owed a row for each flag, or on the pending list, and none is both;
// and the list only shrinks from the one it began as, so a
// first-half command, or a new one, cannot join it.
//
// What it costs when this fails: a new command ships with flags no row holds and nothing says so,
// or a first-half command is moved onto the list to quiet the coverage test.
func TestThePendingListIsTheSecondHalf(t *testing.T) {
	t.Parallel()
	for _, c := range pendingFlagCommands {
		if slices.Contains(firstHalfCommands, c) {
			t.Errorf("%s is a first-half command, whose flags rows hold, and is on the pending list", c)
		}
		if !slices.Contains(pendingAtV06, c) {
			t.Errorf("%s joined the pending list, which only shrinks: give its flags rows", c)
		}
	}
	listed := helpCommands(t)
	if len(listed) < 40 {
		t.Fatalf("skein's help lists %d commands, so this proves little: %v", len(listed), listed)
	}
	for _, c := range listed {
		if !slices.Contains(firstHalfCommands, c) && !slices.Contains(pendingFlagCommands, c) {
			t.Errorf("skein %s is in skein --help, and is neither a first-half command nor pending: give its flags rows", c)
		}
	}
	for _, c := range firstHalfCommands {
		if r := clitest.Run(t, nil, append(strings.Fields(c), "--help")...); r.Code != 0 {
			t.Errorf("skein %s --help: exit %d, and it is a first-half command", c, r.Code)
		}
	}
}

// allFlagRows is every flagRow slice of the package, by name, so a new slice is
// one more line here. readsFlagRows is the reads: status and report, pending
// commands, and the lists of agent, team and kind, which are not.
func allFlagRows() []flagRow {
	return slices.Concat(flagRows, globalFlagRows, runJSONFlagRows, initFlagRows, parkFlagRows, setupFlagRows, stopFlagRows, upFlagRows, agentJSONFlagRows, sendFlagRows, planFlagRows(), readsFlagRows, updateFlagRows, tuiFlagRows, verifyFlagRows)
}

// rootFlags are the root's own flags, which every command inherits and its help lists: they are
// held once, for the root, not owed again by each command.
var rootFlags = []string{"--file", "--fleet", "--dry-run", "--quiet", "--json", "--plain", "--no-color", "--no-input", "--yes", "--debug", "--version"} //nolint:gochecknoglobals // a fixed list the tests read

// heldBy names, for a first-half command's flag no flagRow names, the test that holds it: an
// ordinary test whose body runs the command with the flag, or a helper of its rows that a Test
// function calls. The cover test reads that body and finds both as string literals, and for a
// helper finds the Test that calls it, so an entry cannot claim a test that does not run the flag.
// "" is the root.
var heldBy = map[string]map[string]string{
	"": {"--file": "TestTheRosterIsChosenInTheOrderTheCodeSays", "--fleet": "TestAnUnknownProjectIs64AndAnUnreadableRegistryIs69"},
	"agent start": {
		"--account": "TestAccountFlagPutsAStartOnThatHome", "--apply": "TestAStartIsListedWithItsHomeThenStartedByApply",
		"--fresh": "TestFreshStartsANewSessionThoughAConversationExists",
		"--json":  "TestAQueuedStartSaysItsPlaceAndAnUnreadListRefusesIt", "--past-limit": "TestPastLimitStartsAHeldAgentAndTheLedgerSaysSo",
	},
	"agent run": {
		"--account": "TestAnAgentMayNotGivePastLimitOrAccount", "--apply": "TestRunStartsAnInstanceOfAKindToldItsTask",
		"--past-limit": "TestAnAgentMayNotGivePastLimitOrAccount", "--wait": "TestRunWithNoRoomIsRefusedAtOnceOrExpires",
	},
	"agent pause": {"--apply": "TestASupersetFleetStartsAndStops"},
	"fleet stop":  {"--apply": "stopAllLeavesFirst", "--wait": "stopAllLeavesFirst"},
	"agent stop":  {"--apply": "TestADryStopHoldsNothing", "--wait": "TestADryStopHoldsNothing"},
	"prune":       {"--dry-run": "TestPruneDeletesAnOrphanOnlyOnApply"},
	"data":        {"--json": "TestABackupIsRestoredByTheCommands"},
	"warm":        {"--apply": "TestWarmMakesAWorktreesSetupOutputsOnlyOnApply", "--again": "TestWarmMakesAWorktreesSetupOutputsOnlyOnApply"},
	"agent send":  {"--held": "TestANoteSentToASleepingAgentWakesIt", "--apply": "TestALongNoteIsSentAsAPointerToItsFile", "--body-file": "TestALongNoteIsSentAsAPointerToItsFile", "--decides": "sendDecides", "--opinion": "sendDecides", "--ticket": "sendTicket", "--withdraw": "sendWithdraw"},
}

// knownUnheld are the first-half flags no row and no test holds, each with why. The list
// only shrinks: knownUnheldMax is how long it may be.
var knownUnheld = map[string]string{
	"fleet init --pin": "no row or test runs init with --pin",
}

const knownUnheldMax = 1

// testLiterals is each function of the package's tests by name and the string literals in its
// body, and, for each function, the Test functions whose bodies refer to it by name.
func testLiterals(t *testing.T) (lits map[string][]string, calledBy map[string][]string) {
	t.Helper()
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("the package's test files: %v %v", files, err)
	}
	lits, calledBy = map[string][]string{}, map[string][]string{}
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv != nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BasicLit:
					if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING {
						lits[fn.Name.Name] = append(lits[fn.Name.Name], strings.Fields(s)...)
					}
				case *ast.Ident:
					if strings.HasPrefix(fn.Name.Name, "Test") && n.Name != fn.Name.Name {
						calledBy[n.Name] = append(calledBy[n.Name], fn.Name.Name)
					}
				}
				return true
			})
		}
	}
	return lits, calledBy
}

// helpFlag is a flag's line in a command's --help: its name, after an optional short form.
var helpFlag = regexp.MustCompile(`^\s+(?:-[a-zA-Z]\s+)?(--[a-z][a-z0-9-]*)`)

// helpFlags are the flags skein's help for args lists, --help aside.
func helpFlags(t *testing.T, args ...string) []string {
	t.Helper()
	r := clitest.Run(t, nil, append(slices.Clone(args), "--help")...)
	if r.Code != 0 {
		t.Fatalf("skein %v --help: exit %d:\n%s", args, r.Code, r.Out())
	}
	var out []string
	in := false
	for _, line := range strings.Split(r.Stdout, "\n") {
		if s := strings.TrimSpace(line); s == "FLAGS" || s == "GLOBAL FLAGS" {
			in = true
			continue
		}
		if m := helpFlag.FindStringSubmatch(line); in && m != nil && m[1] != "--help" {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// unheldFlags is every first-half command's flag, and the root's, that no flagRow's flags list
// names, no verified heldBy entry holds and knownUnheld does not name, as "command flag"; and
// what is wrong with the tables themselves.
func unheldFlags(t *testing.T, rows []flagRow, held map[string]map[string]string, known map[string]string) (unheld, wrong []string) {
	t.Helper()
	inRows := map[string]bool{}
	for _, r := range rows {
		for _, f := range r.flags {
			inRows[commandOf(r.args)+" "+f] = true
			if slices.Contains(rootFlags, f) {
				inRows[" "+f] = true
			}
		}
	}
	lits, calledBy := testLiterals(t)
	for cmd, flags := range held {
		for flag, test := range flags {
			body, ok := lits[test]
			switch {
			case !ok:
				wrong = append(wrong, fmt.Sprintf("heldBy names %s for %s %s, and the package has no such test", test, cmd, flag))
			case !strings.HasPrefix(test, "Test") && len(calledBy[test]) == 0:
				wrong = append(wrong, fmt.Sprintf("heldBy names %s for %s %s, a helper no Test function calls", test, cmd, flag))
			case !slices.Contains(body, flag) && !slices.Contains(body, strings.TrimPrefix(flag, "--")):
				wrong = append(wrong, fmt.Sprintf("heldBy names %s for %s %s, and its body never names %s", test, cmd, flag, flag))
			case slices.ContainsFunc(strings.Fields(cmd), func(w string) bool { return !slices.Contains(body, w) }):
				wrong = append(wrong, fmt.Sprintf("heldBy names %s for %s %s, and its body never runs %s", test, cmd, flag, cmd))
			}
		}
	}
	isHeld := func(cmd, flag string) bool {
		_, byTest := held[cmd][flag]
		_, isKnown := known[strings.TrimSpace(cmd+" "+flag)]
		return inRows[cmd+" "+flag] || byTest || isKnown
	}
	for _, f := range helpFlags(t) {
		if !isHeld("", f) {
			unheld = append(unheld, "the root's "+f)
		}
	}
	for _, c := range firstHalfCommands {
		for _, f := range helpFlags(t, strings.Fields(c)...) {
			if !slices.Contains(rootFlags, f) && !isHeld(c, f) {
				unheld = append(unheld, c+" "+f)
			}
		}
	}
	for k := range known {
		at := strings.LastIndex(k, " ")
		cmd, flag := k[:at], k[at+1:]
		if inRows[cmd+" "+flag] || held[cmd][flag] != "" {
			wrong = append(wrong, fmt.Sprintf("knownUnheld names %s, and it is held now: take it off the list", k))
		}
	}
	slices.Sort(unheld)
	slices.Sort(wrong)
	return unheld, wrong
}

// Every flag of the first-half commands and of the root is held: a flagRow's
// flags list names it, or heldBy names an ordinary test whose body runs the command with it (read
// from the source, so the claim is checked), or knownUnheld says why, a list that only
// shrinks. And a pending command that gains a row is told to leave the pending list.
//
// What it costs when this fails: a flag a refactor moves keeps its help line and loses what it
// did, and nothing reds, as agent send --body-file was held only by their help.
func TestEveryFirstHalfFlagIsHeld(t *testing.T) {
	t.Parallel()
	unheld, wrong := unheldFlags(t, allFlagRows(), heldBy, knownUnheld)
	for _, u := range unheld {
		t.Errorf("%s is held by no row, no heldBy test and no knownUnheld line: give it a row", u)
	}
	for _, w := range wrong {
		t.Error(w)
	}
	if len(knownUnheld) > knownUnheldMax {
		t.Errorf("knownUnheld holds %d, and it may hold at most %d: it only shrinks", len(knownUnheld), knownUnheldMax)
	}
	for _, r := range allFlagRows() {
		if c := commandOf(r.args); slices.Contains(pendingFlagCommands, c) && !slices.Contains(pendingRowsAllowed, c) {
			t.Errorf("%s has a row (%q) and is on the pending list: take it off, and give each of its flags a row", c, r.name)
		}
	}
}
