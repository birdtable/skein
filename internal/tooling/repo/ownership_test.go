package repo

// The check of the matrix, testdata/ownership.tsv: each product domain has
// one owner, the Engine; the other apps are its clients; a column is an app
// whose code is in the tree; and the page, held also against what its Go
// side imports, is only a client.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// ownershipOwner is the app that owns every domain: the others ask it.
const ownershipOwner = "Skein Engine"

// ownershipApps are the matrix's columns, each with the folder that holds
// its code: an app has a column once that code is in the tree.
func ownershipApps() map[string]string {
	return map[string]string{
		"Skein CLI":    "cmd/skein",
		"Skein Engine": "cmd/skein-engine",
		"Skein Web":    "site",
	}
}

// uiPackages are the Go side of the UI column: the page the binary carries.
// The UI reads only the four APIs, so they import no package of
// the facts or domain layers.
func uiPackages() []string { return []string{"internal/surfaces/view/web"} }

// ownershipFaults holds each row of m to the check.
func ownershipFaults(m ownershipMatrix) []string {
	var out []string
	for _, name := range m.order {
		var owners []string
		for j, c := range m.rows[name] {
			col := m.columns[j]
			if c == "O" {
				owners = append(owners, col)
			}
			if ownershipUIColumns()[col] && c != "" && c != "C" {
				out = append(out, fmt.Sprintf("%s, column %q, holds %s: a UI column is only a client", name, col, c))
			}
		}
		if !slices.Equal(owners, []string{ownershipOwner}) {
			out = append(out, fmt.Sprintf("%s is owned by %q: its one owner is %s", name, owners, ownershipOwner))
		}
	}
	return out
}

// ownershipColumnFaults is each column of m that is no app with code under
// root, and each app of apps that has no column.
func ownershipColumnFaults(m ownershipMatrix, root string, apps map[string]string) []string {
	var out []string
	for _, col := range m.columns {
		dir, ok := apps[col]
		if !ok {
			out = append(out, fmt.Sprintf("column %q is no app of ownershipApps", col))
			continue
		}
		if info, err := os.Stat(filepath.Join(root, dir)); err != nil || !info.IsDir() {
			out = append(out, fmt.Sprintf("column %q has no code: %s is not in the tree", col, dir))
		}
	}
	for app := range apps {
		if !slices.Contains(m.columns, app) {
			out = append(out, fmt.Sprintf("%s has code and no column", app))
		}
	}
	slices.Sort(out)
	return out
}

// uiImportFaults is each import of the UI's Go side, in imports, of a
// package of the facts or domain layers.
func uiImportFaults(module string, imports map[string][]string, places map[string]place, ui []string) []string {
	var out []string
	for _, rel := range ui {
		deps, ok := imports[module+"/"+rel]
		if !ok {
			out = append(out, fmt.Sprintf("%s is no package of the module: the UI's Go side moved, and uiPackages did not", rel))
			continue
		}
		for _, d := range deps {
			to, ok := strings.CutPrefix(d, module+"/")
			if !ok {
				continue
			}
			if p, placed, _ := placeOf(to, places); placed && (p.layer == facts || p.layer == domain) {
				out = append(out, fmt.Sprintf("%s, the UI's Go side, imports %s (%s): the UI reads only the four APIs", rel, to, layerName[p.layer]))
			}
		}
	}
	slices.Sort(out)
	return out
}

// The ownership matrix keeps its check, its columns are the apps with code,
// and the page's Go side imports nothing the UI column says it is a client of.
//
// What it costs when this fails: two apps own one domain, a column names a
// program that does not exist, or the page holds code of its own, and the
// two copies drift.
func TestOwnershipMatrixAgreesWithTheTree(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("testdata", "ownership.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	m, _ := parseOwnership(string(b)) // TestOwnershipParses reports the parse's own faults
	if len(m.order) == 0 {
		t.Fatal("the matrix has no rows, so this checked nothing")
	}
	module, imports := goImports(t)
	for _, f := range slices.Concat(ownershipFaults(m), ownershipColumnFaults(m, filepath.Join("..", "..", ".."), ownershipApps()), uiImportFaults(module, imports, legacy, uiPackages())) {
		t.Error(f)
	}
}

// The check, against planted matrices, trees and imports: each fault reds,
// naming its row or column, and a matrix that keeps the rules passes.
func TestTheOwnershipCheckFindsEachFault(t *testing.T) {
	t.Parallel()
	const head = "domain\tSkein CLI\tSkein Engine\tSkein Web\n"
	for _, c := range []struct{ name, rows, want string }{
		{"the rules kept", "D1 roster\tC\tO\tC\nD7 floor\t\tO\t\n", ""},
		{"the CLI owns", "D1 roster\tO\tC\tC\n", `D1 roster is owned by ["Skein CLI"]: its one owner is Skein Engine`},
		{"two owners", "D1 roster\tO\tO\tC\n", `D1 roster is owned by ["Skein CLI" "Skein Engine"]`},
		{"no owner", "D2 policy\tC\tC\t\n", "D2 policy is owned by []"},
		{"an E in the UI column", "D9 change\tC\tO\tE\n", `D9 change, column "Skein Web", holds E`},
	} {
		m, _ := parseOwnership(head + c.rows)
		got := strings.Join(ownershipFaults(m), "\n")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
		}
	}

	root := isolate.TempDir(t)
	if err := os.MkdirAll(filepath.Join(root, "cmd", "skein"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, _ := parseOwnership("domain\tSkein CLI\tSkein Engine\tSkein Server\n")
	found := ownershipColumnFaults(m, root, map[string]string{"Skein CLI": "cmd/skein", "Skein Engine": "cmd/skein-engine", "Skein Web": "site"})
	wantColumns := []string{
		`Skein Web has code and no column`,
		`column "Skein Engine" has no code: cmd/skein-engine is not in the tree`,
		`column "Skein Server" is no app of ownershipApps`,
	}
	if !slices.Equal(found, wantColumns) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(found, "\n"), strings.Join(wantColumns, "\n"))
	}

	const mod = "example.com/skein"
	imports := map[string][]string{mod + "/internal/surfaces/view/web": {"embed", mod + "/internal/kernel/spec", mod + "/internal/facts/ledger", mod + "/internal/domain/state"}}
	got := uiImportFaults(mod, imports, nil, []string{"internal/surfaces/view/web", "internal/view/gone"})
	want := []string{
		"internal/surfaces/view/web, the UI's Go side, imports internal/domain/state (L3 domain): the UI reads only the four APIs",
		"internal/surfaces/view/web, the UI's Go side, imports internal/facts/ledger (L2 facts): the UI reads only the four APIs",
		"internal/view/gone is no package of the module: the UI's Go side moved, and uiPackages did not",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
