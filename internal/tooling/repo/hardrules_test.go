package repo

// The hard rules have a table: twelve rows, each a check over
// the tree and a violation planted to see it go red. A rule with no check
// is a wish, and a check that cannot go red is not a check. Each rule's own
// file fills its row from init, so a later ticket adds a file and never
// edits this one.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// hardRuleCount is how many hard rules 7.7 lists.
const hardRuleCount = 12

// A hardRule is one row: its number in 7.7, a short name, Holds, which
// returns what the real tree breaks (nothing when it holds), and Planted,
// which runs the same check over a planted violation and returns what it
// found (something, or the check cannot go red).
type hardRule struct {
	N       int
	Name    string
	Holds   func(t *testing.T) []string
	Planted func(t *testing.T) []string
}

var hardRules = map[int]hardRule{}

// owedDir holds one file a rule whose row is not written, named <n>.txt
// and holding the ticket that writes it. Only a
// number here may have no row, and a number here that has one is a fault: the
// set only shrinks, as layers' baseline does. A ticket that fills its row
// deletes its own file, so two such tickets never edit the same line.
const owedDir = "testdata/hardrules-owed"

// readOwed reads dir into the map the table is checked against. A file that
// is not <n>.txt, or that names no ticket, is an error: an owed rule with no
// ticket is a wish.
func readOwed(dir string) (map[int]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for _, e := range entries {
		n, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".txt"))
		if err != nil || !strings.HasSuffix(e.Name(), ".txt") || n < 1 || n > hardRuleCount {
			return nil, fmt.Errorf("%s/%s is not <n>.txt for a rule from 1 to %d", dir, e.Name(), hardRuleCount)
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		ticket := strings.TrimSpace(string(b))
		if ticket == "" {
			return nil, fmt.Errorf("%s/%s names no ticket", dir, e.Name())
		}
		out[n] = ticket
	}
	return out, nil
}

// registerHardRule fills a row, from the init of the file that holds the
// rule. A number twice is a mistake caught at once.
func registerHardRule(r hardRule) {
	if _, ok := hardRules[r.N]; ok {
		panic(fmt.Sprintf("hard rule %d is registered twice", r.N))
	}
	hardRules[r.N] = r
}

// hardRuleFaults is what the table finds wrong with rows: each number from
// 1 to hardRuleCount with no row, each row that is not one of those numbers,
// a row with no check or no planted violation, the faults a check finds on
// the real tree and a planted violation no check sees.
func hardRuleFaults(t *testing.T, rows map[int]hardRule, owed map[int]string) []string {
	t.Helper()
	var out []string
	for n := 1; n <= hardRuleCount; n++ {
		r, ok := rows[n]
		switch {
		case !ok && owed[n] != "":
		case !ok:
			out = append(out, fmt.Sprintf("hard rule %d has no row: give it a check and a planted violation in its own file", n))
		case r.Holds == nil || r.Planted == nil:
			out = append(out, fmt.Sprintf("hard rule %d (%s) has no Holds or no Planted", n, r.Name))
		default:
			if owed[n] != "" {
				out = append(out, fmt.Sprintf("hard rule %d has a row and is still owed (%s): take it out of owed", n, owed[n]))
			}
			for _, f := range r.Holds(t) {
				out = append(out, fmt.Sprintf("hard rule %d (%s) is broken on the tree: %s", n, r.Name, f))
			}
			if len(r.Planted(t)) == 0 {
				out = append(out, fmt.Sprintf("hard rule %d (%s) sees no fault in its planted violation: a rule that cannot go red is not a rule", n, r.Name))
			}
		}
	}
	for n := range rows {
		if n < 1 || n > hardRuleCount {
			out = append(out, fmt.Sprintf("hard rule %d is not one of the %d rules", n, hardRuleCount))
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a rule 7.7 calls hard is held by nothing,
// or by a check that no violation ever reds, and the plan's claim that each
// rule has a repo test is not true.
func TestEveryHardRuleHasACheckAndAPlantedViolation(t *testing.T) {
	owed, err := readOwed(owedDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range hardRuleFaults(t, hardRules, owed) {
		t.Error(f)
	}
}

// The table's own test, against rows planted for it: a missing number, a
// row out of range, a rule broken on the tree and a violation unseen.
func TestTheHardRuleTableFindsWhatIsWrongWithItsRows(t *testing.T) {
	none := func(*testing.T) []string { return nil }
	one := func(*testing.T) []string { return []string{"a fault"} }
	rows := map[int]hardRule{}
	for n := 1; n <= hardRuleCount; n++ {
		rows[n] = hardRule{N: n, Name: "r", Holds: none, Planted: one}
	}
	if got := hardRuleFaults(t, rows, nil); len(got) != 0 {
		t.Fatalf("whole rows were refused: %v", got)
	}
	delete(rows, 4)
	rows[13] = hardRule{N: 13, Name: "r", Holds: none, Planted: one}
	rows[5] = hardRule{N: 5, Name: "five", Holds: one, Planted: one}
	rows[6] = hardRule{N: 6, Name: "six", Holds: none, Planted: none}
	rows[7] = hardRule{N: 7, Name: "seven"}
	want := []string{
		"hard rule 13 is not one of the 12 rules",
		"hard rule 4 has no row: give it a check and a planted violation in its own file",
		"hard rule 5 (five) is broken on the tree: a fault",
		"hard rule 6 (six) sees no fault in its planted violation: a rule that cannot go red is not a rule",
		"hard rule 7 (seven) has no Holds or no Planted",
	}
	rows[8] = hardRule{N: 8, Name: "eight", Holds: none, Planted: one}
	want = append(want, "hard rule 8 has a row and is still owed (T-8): take it out of owed", "hard rule 9 has a row and is still owed (T-9): take it out of owed")
	slices.Sort(want)
	if got := hardRuleFaults(t, rows, map[int]string{8: "T-8", 9: "T-9"}); !slices.Equal(got, want) {
		t.Errorf("found:\n%q\nwant:\n%q", got, want)
	}
}
