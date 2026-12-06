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

// A-27 (#3539), #3861: arch.ports.24, no operating system named anywhere, wins over go.layout.1
// for skein's files, and each file that still names one, by any kind the OS-code scan reads
// (oscode_test.go), has a row in gate/exemptions.yaml, which only falls: a row is its file, it
// names the skein ticket that retires it, and .golangci.yml's arch.ports.24 exclusion is exactly
// the rows' files that depguard reads as one (osFiles).
//
// What it costs when this fails: a new file names an operating system with no row and no ticket to
// take it out, or a retired file keeps a row and its exclusion, which then spares whatever comes
// next at that path.
func TestEveryOSFileHasAnExemptionRowAndEveryRowAFile(t *testing.T) {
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
	for _, f := range exemptionFindings(t, tree, rows) {
		t.Error(f)
	}

	// .golangci.yml's arch.ports.24 exclusion spares exactly the rows' files that depguard's
	// rows or a system's file name reach.
	depguard := osFiles(t, tree)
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

// exemptionFindings is what is wrong between the tree and the rows: a row that is not whole, a
// row whose file is gone or carries no operating-system code now, and a file that carries some
// with no row.
func exemptionFindings(t *testing.T, tree map[string]treeFile, rows []exemptionRow) []string {
	t.Helper()
	var out []string
	want := osCodeFiles(t, tree)
	have := map[string]bool{}
	ids := map[string]bool{}
	ticket := regexp.MustCompile(`https://github\.com/birdtable/skein/issues/[0-9]+\)?$`)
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
		case !ticket.MatchString(r["reason"]):
			out = append(out, fmt.Sprintf("gate/exemptions.yaml: %s's reason names no skein ticket: %q", p, r["reason"]))
		case r["owner"] == "" || r["expires"] == "":
			out = append(out, "gate/exemptions.yaml: "+p+" has no owner or no expiry")
		}
		have[p], ids[r["id"]] = true, true
		if _, ok := tree[p]; !ok {
			out = append(out, "gate/exemptions.yaml: "+p+" is no file: its row is retired with it")
		} else if want[p] == nil {
			out = append(out, "gate/exemptions.yaml: "+p+" names no operating system now: delete its row")
		}
	}
	for _, p := range slices.Sorted(maps.Keys(want)) {
		if !have[p] {
			out = append(out, fmt.Sprintf("%s carries operating-system code (%s) with no row in gate/exemptions.yaml (arch.ports.24): move it to the platform library that covers the need, or ask the platform lane", p, strings.Join(want[p], ", ")))
		}
	}
	return out
}
