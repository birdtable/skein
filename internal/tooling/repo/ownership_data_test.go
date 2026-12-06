package repo

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

// ownershipUIColumns are the deliverables that hold only C.
var ownershipUIColumns = map[string]bool{"Web UI": true, "Desktop client": true, "Phone": true}

var ownershipDomain = regexp.MustCompile(`^D([1-9]|[12][0-9]|30) \S`)

// ownershipMatrix is testdata/ownership.tsv: the columns after "domain", and
// each domain's cells, in the file's order.
type ownershipMatrix struct {
	columns []string
	rows    map[string][]string
	order   []string
}

// parseOwnership reads the matrix and returns every fault it holds.
func parseOwnership(text string) (ownershipMatrix, []string) {
	m := ownershipMatrix{rows: map[string][]string{}}
	var bad []string
	for i, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cells := strings.Split(line, "\t")
		if m.columns == nil {
			m.columns = cells[1:]
			continue
		}
		bad = append(bad, ownershipRowFaults(&m, i+1, cells)...)
	}
	if m.columns == nil {
		bad = append(bad, "no header row")
	}
	return m, bad
}

// ownershipRowFaults checks one domain row against the header and files it.
func ownershipRowFaults(m *ownershipMatrix, n int, cells []string) []string {
	var bad []string
	name := cells[0]
	if !ownershipDomain.MatchString(name) {
		bad = append(bad, fmt.Sprintf("line %d: %q is not a domain D1..D30 with a name", n, name))
	}
	if _, dup := m.rows[name]; dup {
		bad = append(bad, fmt.Sprintf("line %d: %q twice", n, name))
	}
	if len(cells)-1 != len(m.columns) {
		return append(bad, fmt.Sprintf("line %d: %q has %d cells for %d columns", n, name, len(cells)-1, len(m.columns)))
	}
	for j, c := range cells[1:] {
		col := m.columns[j]
		switch {
		case c != "" && c != "O" && c != "E" && c != "C":
			bad = append(bad, fmt.Sprintf("line %d: %q, column %q: %q is not O, E, C or empty", n, name, col, c))
		case ownershipUIColumns[col] && c != "" && c != "C":
			bad = append(bad, fmt.Sprintf("line %d: %q, column %q: a UI column holds only C, not %q", n, name, col, c))
		}
	}
	m.rows[name] = cells[1:]
	m.order = append(m.order, name)
	return bad
}

func TestOwnershipParses(t *testing.T) {
	b, err := os.ReadFile("testdata/ownership.tsv")
	if err != nil {
		t.Fatal(err)
	}
	m, bad := parseOwnership(string(b))
	for _, f := range bad {
		t.Error(f)
	}
	if len(m.columns) != 11 {
		t.Errorf("%d deliverable columns, the matrix has 11", len(m.columns))
	}
	if len(m.order) != 27 {
		t.Errorf("%d domain rows, the matrix has 27", len(m.order))
	}
}

func TestOwnershipParserRefuses(t *testing.T) {
	head := "domain\tCLI\tWeb UI\n"
	for name, text := range map[string]string{
		"a cell outside O, E, C":      head + "D1 roster\tX\tC\n",
		"a domain row without a cell": head + "D1 roster\tO\n",
		"an O in a UI column":         head + "D1 roster\tO\tO\n",
		"a domain twice":              head + "D1 roster\tO\tC\nD1 roster\tO\tC\n",
		"a row that is no domain":     head + "roster\tO\tC\n",
	} {
		if _, bad := parseOwnership(text); len(bad) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, bad := parseOwnership(head + "# note\nD1 roster\tO\t\nD30 proof\t\tC\n"); len(bad) != 0 {
		t.Errorf("a whole matrix was refused: %v", bad)
	}
}
