package repo

// testdata/pairs.tsv holds the caller/callee pairs
// with the mechanism each uses. This is the parse and its checks.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type pairRow struct {
	caller, callee string
	mechanisms     []int
	sync, crosses  string
	line           int
}

var domainID = regexp.MustCompile(`^D([0-9]{1,2})$`)

// pairParties are the callers and callees that are not a domain: the slots a
// domain fills, and the processes at either end of the fourth mechanism.
var pairParties = []string{"slot:Placer", "slot:Account", "slot:Forge", "slot:Source", "slot:Notifier", "check", "learner", "runner", "server", "form", "machine"}

// parsePairRow reads one row's cells: its mechanisms, its two parties and the
// words beside them.
func parsePairRow(n int, f []string) (r pairRow, faults []string) {
	r = pairRow{caller: f[0], callee: f[1], sync: f[3], crosses: f[4], line: n}
	for _, m := range strings.Split(f[2], ",") {
		v, err := strconv.Atoi(m)
		if err != nil || v < 1 || v > 4 {
			faults = append(faults, fmt.Sprintf("pairs.tsv:%d: mechanism %q is outside 1..4", n, m))
			continue
		}
		r.mechanisms = append(r.mechanisms, v)
	}
	for _, p := range []string{r.caller, r.callee} {
		if m := domainID.FindStringSubmatch(p); m != nil {
			if d, _ := strconv.Atoi(m[1]); d < 1 || d > 30 {
				faults = append(faults, fmt.Sprintf("pairs.tsv:%d: %s is not a domain, D1..D30", n, p))
			}
		} else if !slices.Contains(pairParties, p) {
			faults = append(faults, fmt.Sprintf("pairs.tsv:%d: %q is neither a domain nor a named party", n, p))
		}
	}
	if r.sync == "" || r.crosses == "" {
		faults = append(faults, fmt.Sprintf("pairs.tsv:%d says nothing of its sync or what crosses", n))
	}
	return r, faults
}

// parsePairs reads the table: a header, then a row of five tab-separated
// cells a line; blank and # lines are skipped. A fault is a row that cannot
// be read, a mechanism outside 1..4, a party that is neither a domain D1..D30
// nor a named party, or a pair twice.
func parsePairs(text string) (rows []pairRow, faults []string) {
	seen := map[string]int{}
	header := false
	for n, line := range strings.Split(text, "\n") {
		n++
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			faults = append(faults, fmt.Sprintf("pairs.tsv:%d wants 5 tab-separated cells, got %d", n, len(f)))
			continue
		}
		if !header {
			header = true
			if !slices.Equal(f, []string{"caller", "callee", "mechanism", "sync", "what crosses"}) {
				faults = append(faults, fmt.Sprintf("pairs.tsv:%d is not the header caller, callee, mechanism, sync, what crosses", n))
			}
			continue
		}
		r, rf := parsePairRow(n, f)
		faults = append(faults, rf...)
		key := r.caller + " -> " + r.callee
		if first, dup := seen[key]; dup {
			faults = append(faults, fmt.Sprintf("pairs.tsv:%d: the pair %s is also on line %d", n, key, first))
		}
		seen[key] = n
		rows = append(rows, r)
	}
	if !header {
		faults = append(faults, "pairs.tsv has no header")
	}
	return rows, faults
}

// pairCycles are the resolved cycles: D1 calls D5 and D28 and only
// by mechanism 1; neither calls D1 by mechanism 1. And, beside them, any cycle
// of mechanism-1 calls among the domains, since the graph is acyclic by layer.
func pairCycles(rows []pairRow) []string {
	var out []string
	edges := map[string][]string{}
	for _, r := range rows {
		one := slices.Contains(r.mechanisms, 1)
		if r.caller == "D1" && (r.callee == "D5" || r.callee == "D28") && (!one || len(r.mechanisms) != 1) {
			out = append(out, fmt.Sprintf("pairs.tsv:%d: D1 -> %s is mechanism 1 only", r.line, r.callee))
		}
		if (r.caller == "D5" || r.caller == "D28") && r.callee == "D1" && one {
			out = append(out, fmt.Sprintf("pairs.tsv:%d: %s -> D1 is a mechanism 1 call, which makes a cycle with D1 -> %s", r.line, r.caller, r.caller))
		}
		if one && domainID.MatchString(r.caller) && domainID.MatchString(r.callee) {
			edges[r.caller] = append(edges[r.caller], r.callee)
		}
	}
	for _, need := range []string{"D5", "D28"} {
		if !slices.ContainsFunc(rows, func(r pairRow) bool {
			return r.caller == "D1" && r.callee == need && slices.Equal(r.mechanisms, []int{1})
		}) {
			out = append(out, "pairs.tsv has no D1 -> "+need+" of mechanism 1")
		}
	}
	state := map[string]int{} // 1 on the path, 2 done
	var walk func(n string, path []string)
	walk = func(n string, path []string) {
		state[n] = 1
		for _, m := range edges[n] {
			switch state[m] {
			case 0:
				walk(m, append(path, m))
			case 1:
				out = append(out, "a cycle of mechanism 1 calls: "+strings.Join(append(path, m), " -> "))
			}
		}
		state[n] = 2
	}
	nodes := make([]string, 0, len(edges))
	for n := range edges {
		nodes = append(nodes, n)
	}
	slices.Sort(nodes)
	for _, n := range nodes {
		if state[n] == 0 {
			walk(n, []string{n})
		}
	}
	return out
}

func pairFaults(text string) []string {
	rows, faults := parsePairs(text)
	return slices.Concat(faults, pairCycles(rows))
}

// pairs.tsv parses, has no pair twice, has D1 -> D5 and D1 -> D28
// only as mechanism 1 and no mechanism 1 call back, and the check reds each of
// those written wrong.
//
// What it costs when this fails: the table the domains are held to has a
// cycle in it or a pair counted twice, so a reviewer comparing it with the
// contracts compares it with something that cannot be right.
func TestPairTableParses(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "pairs.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range pairFaults(string(b)) {
		t.Error(f)
	}
	if rows, _ := parsePairs(string(b)); len(rows) < 40 {
		t.Errorf("pairs.tsv holds %d pairs, want the 45 or so of 7.6", len(rows))
	}

	const head = "caller\tcallee\tmechanism\tsync\twhat crosses\n"
	const good = "D1\tD5\t1\tsync\tv\nD1\tD28\t1\tsync\tv\nD5\tD10\t2\tasync\tv\n"
	for _, c := range []struct{ name, text, want string }{
		{"the good table", head + good, ""},
		{"D5 calling D1 by mechanism 1", head + good + "D5\tD1\t1\tsync\tv\n", "D5 -> D1 is a mechanism 1 call"},
		{"D28 calling D1 by mechanism 1", head + good + "D28\tD1\t1,2\tsync\tv\n", "D28 -> D1 is a mechanism 1 call"},
		{"D5 reading D1 from the record", head + good + "D5\tD1\t2\tasync\tv\n", ""},
		{"D1 to D5 as a fact", head + strings.Replace(good, "D1\tD5\t1", "D1\tD5\t2", 1), "D1 -> D5 is mechanism 1 only"},
		{"D1 to D28 missing", head + "D1\tD5\t1\tsync\tv\n", "no D1 -> D28"},
		{"a longer cycle", head + good + "D5\tD6\t1\tsync\tv\nD6\tD1\t1\tsync\tv\nD1\tD6\t1\tsync\tv\n", "a cycle of mechanism 1 calls"},
		{"a pair twice", head + good + "D1\tD5\t1\tsync\tv\n", "the pair D1 -> D5 is also on line"},
		{"mechanism 5", head + good + "D2\tD3\t5\tsync\tv\n", `mechanism "5" is outside 1..4`},
		{"mechanism 0", head + good + "D2\tD3\t0\tsync\tv\n", `mechanism "0" is outside 1..4`},
		{"a domain D31", head + good + "D31\tD3\t1\tsync\tv\n", "D31 is not a domain"},
		{"an unknown party", head + good + "D2\tthe moon\t1\tsync\tv\n", "neither a domain nor a named party"},
		{"a short row", head + good + "D2\tD3\t1\n", "wants 5 tab-separated cells"},
		{"no header", good, "is not the header"},
	} {
		got := strings.Join(pairFaults(c.text), "\n")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
		}
	}
}
