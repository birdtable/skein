package repo

import (
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// osName is a Go file named for an operating system, as a build constraint reads its name.
var osName = regexp.MustCompile(`_(aix|android|darwin|dragonfly|freebsd|illumos|ios|js|linux|netbsd|openbsd|plan9|solaris|unix|wasip1|windows)(_[a-z0-9]+)?(_test)?\.go$`)

// osImport is whether an import path is one arch.ports.24 keeps in the platform libraries.
func osImport(p string) bool {
	return p == "syscall" || p == "golang.org/x/sys" || strings.HasPrefix(p, "golang.org/x/sys/") ||
		strings.HasPrefix(p, "github.com/shirou/gopsutil")
}

// osFiles are the tracked Go files outside testdata that arch.ports.24 refuses: a file named for
// an operating system that is not a test, and any file that imports syscall, golang.org/x/sys or
// gopsutil.
func osFiles(t *testing.T, tree map[string]treeFile) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	fset := token.NewFileSet()
	for rel, f := range tree {
		if !strings.HasSuffix(rel, ".go") || strings.Contains(rel, "testdata/") {
			continue
		}
		if osName.MatchString(rel) && !strings.HasSuffix(rel, "_test.go") {
			out[rel] = true
			continue
		}
		file, err := parser.ParseFile(fset, rel, f.Data, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		for _, imp := range file.Imports {
			if p, err := strconv.Unquote(imp.Path.Value); err == nil && osImport(p) {
				out[rel] = true
			}
		}
	}
	return out
}

// exemptionRow is one row of gate/exemptions.yaml, its fields as written.
type exemptionRow map[string]string

// exemptionRows reads gate/exemptions.yaml's rows: each starts "  - id:", and its fields are the
// lines indented under it. The file is flat, one scalar a field, so a line reader is enough.
func exemptionRows(t *testing.T, b []byte) []exemptionRow {
	t.Helper()
	var rows []exemptionRow
	field := regexp.MustCompile(`^(  - |    )([a-z]+): (.*)$`)
	for line := range strings.Lines(string(b)) {
		m := field.FindStringSubmatch(strings.TrimRight(line, "\n"))
		if m == nil {
			continue
		}
		if m[1] == "  - " {
			rows = append(rows, exemptionRow{})
		}
		if len(rows) == 0 {
			t.Fatalf("gate/exemptions.yaml: a field before the first row: %q", line)
		}
		v := m[3]
		if u, err := strconv.Unquote(v); err == nil {
			v = u
		}
		rows[len(rows)-1][m[2]] = v
	}
	return rows
}

// A-27: arch.ports.24, no operating system named anywhere, wins over go.layout.1 for skein's files,
// and each file that still carries a system's code has a row in gate/exemptions.yaml, which gate
// oswords holds to the tree on every branch push. Each row is whole: its rule, its file as its exit,
// what retires it, an owner and an expiry. And .golangci.yml's arch.ports.24 exclusion spares exactly
// the rows' files that depguard reads as one (osFiles).
//
// What it costs when this fails: a row says nothing of what takes it out, or a retired file keeps
// the linter's exclusion, which then spares whatever comes next at that path.
func TestTheExemptionRowsAreWhole(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	ex, ok := tree["gate/exemptions.yaml"]
	if !ok {
		t.Fatal("gate/exemptions.yaml is not tracked")
	}
	rows := exemptionRows(t, ex.Data)
	if len(rows) == 0 {
		t.Error("gate/exemptions.yaml has no row the reader knows")
	}
	for _, f := range exemptionFindings(rows) {
		t.Error(f)
	}

	// .golangci.yml's arch.ports.24 exclusion spares exactly the rows' files that depguard's
	// rows or a system's file name reach.
	depguard := osFiles(t, tree)
	for rel := range depguard {
		if !slices.ContainsFunc(rows, func(r exemptionRow) bool { return r["path"] == rel }) {
			t.Errorf("%s is a file depguard refuses, with no row in gate/exemptions.yaml", rel)
		}
	}
	lint := string(tree[".golangci.yml"].Data)
	m := regexp.MustCompile(`(?m)^      - path: (\S+)\n        linters: \[depguard\]\n        text: "arch\\\\\.ports\\\\\.24:"$`).FindStringSubmatch(lint)
	if m == nil {
		t.Fatal(".golangci.yml has no depguard exclusion for arch.ports.24")
	}
	spared, err := regexp.Compile(m[1])
	if err != nil {
		t.Fatalf(".golangci.yml's arch.ports.24 exclusion: %v", err)
	}
	for rel := range tree {
		if strings.HasSuffix(rel, ".go") && spared.MatchString(rel) != depguard[rel] {
			t.Errorf(".golangci.yml's arch.ports.24 exclusion and gate/exemptions.yaml disagree on %s", rel)
		}
	}
}

// exemptionFindings is what is wrong with rows by themselves: a file or an id twice, and a row that
// is not whole.
func exemptionFindings(rows []exemptionRow) []string {
	var out []string
	have, ids := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		p := r["path"]
		switch {
		case have[p]:
			out = append(out, "gate/exemptions.yaml holds "+p+" twice")
		case ids[r["id"]]:
			out = append(out, "gate/exemptions.yaml holds the id "+r["id"]+" twice")
		case r["rule"] != "arch.ports.24":
			out = append(out, fmt.Sprintf("gate/exemptions.yaml: %s's rule is %q, not arch.ports.24", p, r["rule"]))
		case r["exit"] != p:
			out = append(out, fmt.Sprintf("gate/exemptions.yaml: %s's exit is %q, not the file itself", p, r["exit"]))
		case !strings.Contains(r["reason"], "retired when"):
			out = append(out, fmt.Sprintf("gate/exemptions.yaml: %s's reason names not what retires it: %q", p, r["reason"]))
		case r["owner"] == "" || r["expires"] == "":
			out = append(out, "gate/exemptions.yaml: "+p+" has no owner or no expiry")
		}
		have[p], ids[r["id"]] = true, true
	}
	return out
}

// Each way a row can be less than whole is a finding, and a whole one is none.
//
// What it costs when this fails: a row with no reason, or a second one for a file, passes for good.
func TestEachFaultOfAnExemptionRowIsAFinding(t *testing.T) {
	t.Parallel()
	whole := func(change map[string]string) exemptionRow {
		r := exemptionRow{"id": "a", "rule": "arch.ports.24", "path": "p/a.go", "exit": "p/a.go", "reason": "retired when it moves", "owner": "skein", "expires": "2027-06-30"}
		maps.Copy(r, change)
		return r
	}
	if got := exemptionFindings([]exemptionRow{whole(nil)}); len(got) > 0 {
		t.Errorf("a whole row is refused: %q", got)
	}
	for want, rows := range map[string][]exemptionRow{
		"holds p/a.go twice":     {whole(nil), whole(map[string]string{"id": "b"})},
		"holds the id a twice":   {whole(nil), whole(map[string]string{"path": "p/b.go", "exit": "p/b.go"})},
		"rule is":                {whole(map[string]string{"rule": "x"})},
		"not the file itself":    {whole(map[string]string{"exit": "p/b.go"})},
		"names not what retires": {whole(map[string]string{"reason": "for now"})},
		"no owner or no expiry":  {whole(map[string]string{"owner": ""})},
	} {
		if got := exemptionFindings(rows); len(got) != 1 || !strings.Contains(got[0], want) {
			t.Errorf("want one finding of %q, got %q", want, got)
		}
	}
}
