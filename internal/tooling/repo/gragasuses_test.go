package repo

// .gragas/uses.yaml is the register of libraries as it holds for skein (#3472): what each
// pick bans, and each hand-written copy of a job a pick does. Its bans and .golangci.yml's
// register-bans rule are held to each other, and a copy it calls removed stays gone.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// usesRow is one row of uses.yaml: its section and its fields.
type usesRow struct {
	section string
	field   map[string]string
}

// usesRows reads uses.yaml with a line reader, as exemptionRows does: skein links no YAML
// library, and every value in the file is one quoted line.
func usesRows(b string) ([]usesRow, error) {
	var rows []usesRow
	top := regexp.MustCompile(`^([a-z_]+):$`)
	field := regexp.MustCompile(`^(  - |    )([a-z_]+): (.*)$`)
	section := ""
	for line := range strings.Lines(b) {
		line = strings.TrimRight(line, "\n")
		if m := top.FindStringSubmatch(line); m != nil {
			section = m[1]
			continue
		}
		m := field.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if m[1] == "  - " {
			rows = append(rows, usesRow{section: section, field: map[string]string{}})
		}
		if len(rows) == 0 || section == "" {
			return nil, fmt.Errorf("a field before the first row: %q", line)
		}
		v, err := strconv.Unquote(m[3])
		if err != nil {
			return nil, fmt.Errorf("%q: not one quoted value: %w", line, err)
		}
		rows[len(rows)-1].field[m[2]] = v
	}
	return rows, nil
}

// registerBans is every module .golangci.yml's register-bans rule denies, and every module
// any depguard rule denies.
func registerBans(golangci string) (rule, all []string) {
	pkg := regexp.MustCompile(`^\s+- pkg: (\S+)$`)
	in := false
	for line := range strings.Lines(golangci) {
		line = strings.TrimRight(line, "\n")
		if strings.HasPrefix(line, "        ") && !strings.HasPrefix(line, "         ") && strings.HasSuffix(line, ":") {
			in = strings.TrimSpace(line) == "register-bans:"
		}
		if m := pkg.FindStringSubmatch(line); m != nil {
			all = append(all, m[1])
			if in {
				rule = append(rule, m[1])
			}
		}
	}
	return rule, all
}

// denies says whether a depguard row for one of all covers m: depguard matches a module
// and everything under it.
func denies(all []string, m string) bool {
	return slices.ContainsFunc(all, func(x string) bool { return m == x || strings.HasPrefix(m, x+"/") })
}

// banFaults is each way uses.yaml's bans and .golangci.yml disagree: a module a pick says
// is denied that no depguard row denies, a register-bans row no pick names, and a module
// waiting for a later ticket that is denied already or names no ticket.
func banFaults(rows []usesRow, golangci string) []string {
	rule, all := registerBans(golangci)
	var out []string
	named := map[string]bool{}
	for _, r := range rows {
		if r.section != "picks" {
			continue
		}
		for m := range strings.FieldsSeq(r.field["denied"]) {
			named[m] = true
			if !denies(all, m) {
				out = append(out, fmt.Sprintf("%s: %s is banned and .golangci.yml denies it nowhere", r.field["pick"], m))
			}
		}
		for m := range strings.FieldsSeq(r.field["denied_later"]) {
			if denies(all, m) {
				out = append(out, fmt.Sprintf("%s: %s is denied already; move it to denied", r.field["pick"], m))
			}
			if !regexp.MustCompile(`#\d+`).MatchString(r.field["lands_with"]) {
				out = append(out, fmt.Sprintf("%s: %s waits on no ticket", r.field["pick"], m))
			}
		}
	}
	for _, m := range rule {
		if !named[m] {
			out = append(out, fmt.Sprintf("register-bans denies %s, and no pick in uses.yaml bans it", m))
		}
	}
	return out
}

// removedFaults is each finding uses.yaml calls removed whose pattern still matches a
// file under its paths, each finding with no status, ticket, paths or pattern, and each
// kept one with no note saying which ruling keeps it.
func removedFaults(rows []usesRow, tree map[string]treeFile) []string {
	var out []string
	for _, r := range rows {
		if r.section != "findings" {
			continue
		}
		f := r.field
		if !slices.Contains([]string{"removed", "live", "kept"}, f["status"]) || !regexp.MustCompile(`^#\d+$`).MatchString(f["ticket"]) || f["paths"] == "" || f["pattern"] == "" || f["status"] == "kept" && f["note"] == "" {
			out = append(out, fmt.Sprintf("%s: status %q, ticket %q, paths %q or pattern %q is not whole, or kept with no note", f["where"], f["status"], f["ticket"], f["paths"], f["pattern"]))
			continue
		}
		if f["status"] != "removed" {
			continue
		}
		re, err := regexp.Compile("(?m)" + f["pattern"])
		if err != nil {
			out = append(out, fmt.Sprintf("%s: pattern: %v", f["where"], err))
			continue
		}
		for p, tf := range tree {
			for dir := range strings.FieldsSeq(f["paths"]) {
				if (p == dir || strings.HasPrefix(p, dir+"/")) && re.Match(tf.Data) {
					out = append(out, fmt.Sprintf("%s: removed under %s, and %s still matches %q", f["what"], f["ticket"], p, f["pattern"]))
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a library the register bans comes back into go.mod with no
// lint to stop it, a ban row nobody can trace to its pick stays after the pick moves, or a
// hand-written copy a ticket removed is written again and the register still says it is gone.
func TestGragasUsesHoldsTheGolangciBans(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	uses, ok := tree[".gragas/uses.yaml"]
	if !ok {
		t.Fatal(".gragas/uses.yaml is not tracked")
	}
	rows, err := usesRows(string(uses.Data))
	if err != nil {
		t.Fatalf(".gragas/uses.yaml: %v", err)
	}
	count := map[string]int{}
	for _, r := range rows {
		count[r.section]++
	}
	if count["picks"] == 0 || count["findings"] == 0 {
		t.Fatalf(".gragas/uses.yaml: %d picks and %d findings read", count["picks"], count["findings"])
	}
	golangci := string(tree[".golangci.yml"].Data)
	if rule, _ := registerBans(golangci); len(rule) == 0 {
		t.Fatal(".golangci.yml: no register-bans rule read")
	}
	for _, f := range banFaults(rows, golangci) {
		t.Error(f)
	}
	for _, f := range removedFaults(rows, tree) {
		t.Error(f)
	}

	// Planted: a pick bans a module no row denies.
	planted := append(slices.Clone(rows), usesRow{section: "picks", field: map[string]string{"pick": "planted", "denied": "example.com/planted/atomic"}})
	if got := banFaults(planted, golangci); !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "example.com/planted/atomic") }) {
		t.Errorf("a ban with no deny row was let through: %v", got)
	}
	// Planted: a copy is called kept and says no ruling.
	unruled := []usesRow{{section: "findings", field: map[string]string{"where": "planted", "status": "kept", "ticket": "#1", "paths": "internal", "pattern": "x"}}}
	if got := removedFaults(unruled, tree); len(got) != 1 {
		t.Errorf("a kept copy with no note was let through: %v", got)
	}
	// Planted: a removed copy is written back into the tree.
	back, removed := maps.Clone(tree), 0
	for _, r := range rows {
		if r.section == "findings" && r.field["status"] == "removed" && r.field["what"] != "" {
			removed++
			p := strings.Fields(r.field["paths"])[0] + "/planted.go"
			// Each removed copy's own words, the lock and statfs calls split so no scan of the tree counts it here.
			back[p] = treeFile{Data: []byte("package planted\n\nconst s = \"GIT_INDEX_FILE\"\nvar _ = unix." + "Flock(\nfunc copyNew(src, dst string, f string) {}\nfunc levenshtein(a, b string) int {}\nconst Exit" + "Refused = 75\nvar _ = unix." + "Statfs(\nfunc shell" + "Quote(s string) {}\nfunc bytes" + "Of(n int64) {}\nvar _ = os." + "Rename(\nvar _ = \"launch" + "ctl\"\nimport _ \"go/" + "ast\"\nfunc Iso" + "late() {}\n// charm.land/" + "fang\n// skein proven, .cache/profile, sha256\nvar _, _ = os." + "UserHomeDir()\n")}
		}
	}
	if got := removedFaults(rows, back); removed == 0 || len(got) < removed {
		t.Errorf("of %d removed copies planted back, %d were caught: %v", removed, len(got), got)
	}
}
