package repo

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/register"
)

const registerDir = "../../../docs/register"

// An id in the register is one row, for good: a commit, a test or a comment
// cites it. It is one file named by it, whose heading names it again, so two
// branches that take the same id meet as one file git will not merge
// quietly.
//
// What it costs when this fails: two bugs share a name, and an id in a
// commit no longer says which.
func TestEveryRegisterIdIsOneRow(t *testing.T) {
	rows, err := register.Read(registerDir)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.ID] {
			t.Errorf("%s is a row twice", r.ID)
		}
		seen[r.ID] = true
	}
	ents, err := os.ReadDir(registerDir)
	if err != nil {
		t.Fatal(err)
	}
	// two names that differ only in case are one file on a Mac and two on Linux
	names := map[string]string{}
	for _, e := range ents {
		up := strings.ToUpper(e.Name())
		if was, ok := names[up]; ok {
			t.Errorf("%s and %s differ only in case", was, e.Name())
		}
		names[up] = e.Name()
		if e.IsDir() {
			t.Errorf("%s is a folder in the register's", e.Name())
		}
	}
	if _, err := os.Stat("../../../docs/register.md"); err == nil {
		t.Error("docs/register.md is back: make register-split turns it into rows")
	}
}

// duplicateHeadLines names each non-blank line of the register's README that
// stands twice outside a code block.
func duplicateHeadLines(reg string) []string {
	seen := map[string]int{}
	var out []string
	code := false
	for i, l := range strings.Split(reg, "\n") {
		if strings.HasPrefix(l, "    ") {
			code = true
		} else if strings.TrimSpace(l) != "" {
			code = false
		}
		if strings.TrimSpace(l) == "" || code {
			continue
		}
		if first, ok := seen[l]; ok {
			out = append(out, fmt.Sprintf("line %d repeats line %d of the register's README: %.60q", i+1, first, l))
			continue
		}
		seen[l] = i + 1
	}
	return out
}

// The README is prose two branches never need to edit. The table's head once
// held a list of which id ranges came with which work, and nearly every
// branch added a clause to that one line: under a union merge it was copied
// nine times.
//
// What it costs when this fails: a merge copies a paragraph into the README
// again, and the next reader scrolls past nine of it.
func TestTheRegistersREADMEHoldsNoLineTwice(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(registerDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range duplicateHeadLines(string(b)) {
		t.Error(d)
	}
	if got := duplicateHeadLines("# R\nsame\nsame\n\n    code\n    code\n"); len(got) != 1 {
		t.Errorf("a line twice was not named: %q", got)
	}
}

// staleTestNames are the tests register rows name that no test file holds
// any more. A row that names a test renamed or removed later goes on this list
// until the row names one that is there.
func staleTestNames() map[string]bool {
	return map[string]bool{
		// The repo's shape tests went to linter config or were dropped: the store's import rule is
		// depguard's, and the acceptance suite's binary rule is no test's.
		"TestOnlyTheStoreReachesADatabase":        true,
		"TestOnlyTheAcceptanceSuiteRunsTheBinary": true,
		// Skein Web was removed, and its server's, page's and browser members' tests with it.
		"TestTheServerIsReadOnly":                              true,
		"TestNoAnswerCarriesTheHomeFolder":                     true,
		"TestLocalhostIsTakenOnlyAsLoopback":                   true,
		"TestTheViewTakesMachineTomlsAddress":                  true,
		"TestTheBrowserRunsTakeFreePorts":                      true,
		"TestEveryRouteIsItsGoldenFile":                        true,
		"TestTheViewServesNoStateFolderTheRegistryLacks":       true,
		"TestARouteSaysWhatEachSourceCost":                     true,
		"TestTheParityStampHoldsTheReferenceItWasWrittenFor":   true,
		"TestTheBrowserRunsStartTheBinaryWithAStateOfTheirOwn": true,
		"TestTheRepeatGateRunsTheScreensTestThreeTimes":        true,
		"TestTheWebInstallRunsOnceForEveryWebMember":           true,
		"TestNoMemberInstallsABrowser":                         true,
		"TestAMissingBrowserIsNamedWithItsInstall":             true,
		"TestEventsSayWhatToReadAgain":                         true,
		"TestEveryFixedWaitInTheJourneysIsKeptWithItsReason":   true,
	}
}

var (
	registerTestName = regexp.MustCompile("`((?:Test|Fuzz)[A-Za-z0-9_]+|Tested)`")
	testFuncName     = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)[A-Za-z0-9_]+)\(`)
)

// testsInTheRepo are the names of the Test and Fuzz functions in every test
// file under internal and cmd.
func testsInTheRepo(t *testing.T) map[string]bool {
	t.Helper()
	have := map[string]bool{}
	tree := repoTree(t)
	for _, rel := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, "_test.go") && (strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/"))
	}) {
		for _, m := range testFuncName.FindAllSubmatch(tree[rel].Data, -1) {
			have[string(m[1])] = true
		}
	}
	return have
}

// testsTheRegisterNames are the tests each row names, by the row's file.
func testsTheRegisterNames(t *testing.T) map[string][]string {
	t.Helper()
	ents, err := os.ReadDir(registerDir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".md") || e.Name() == "README.md" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(registerDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range registerTestName.FindAllSubmatch(b, -1) {
			out[e.Name()] = append(out[e.Name()], string(m[1]))
		}
	}
	return out
}

// A register row that says a test holds its fix names a test that is there:
// removing a test whose B- or G- id a row cites reds this, so the test is
// kept or the row says what holds the fix now.
//
// What it costs when this fails: a row says a test holds a fix, the test was
// removed in a clean-up, and nothing holds the fix.
func TestEveryTestARegisterRowNamesExists(t *testing.T) {
	have := testsInTheRepo(t)
	stale := staleTestNames()
	named := map[string]bool{}
	for row, names := range testsTheRegisterNames(t) {
		for _, n := range names {
			named[n] = true
			if !have[n] && !stale[n] {
				t.Errorf("%s names %s, and no test file holds it", row, n)
			}
		}
	}
	for n := range stale {
		if have[n] || !named[n] {
			t.Errorf("staleTestNames holds %s, which is a test again or named by no row: drop it", n)
		}
	}
}
