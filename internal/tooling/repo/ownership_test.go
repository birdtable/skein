package repo

// The check of the matrix, testdata/ownership.tsv: one owner
// per domain per layer, the CLI at Local and the image at Server, every
// other cell E or C; the UI columns only C (7.7 rule 7), held also against
// what the page's Go side imports; and the server-only domains owned only in
// the image (rule 6).

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The matrix's columns, by layer. The CLI owns at Local; its parts (the
// adapters' fillers, the schemas' contracts, the templates' content) are the
// CLI's own, shipped apart, and no second owner. The tui and the docs are
// Local deliverables too, so an O there is a second Local owner. The image
// owns at Server, and the desktop server is the image.
var (
	localOwner  = "CLI"
	localParts  = []string{"Adapters", "Schemas", "Templates"}
	localOthers = []string{"tui", "Docs"}
	serverCols  = []string{"Server image", "Desktop server"}
)

// serverOnly are the domains only the Server layer owns: the CLI is a client
// of hosting, which the image owns (7.9, deliverable 1's table and the
// matrix), so its packages are the server build's alone (rule 6).
var serverOnly = map[string]bool{"D17": true}

// uiPackages are the Go side of the UI columns: the page the binary carries.
// The UI reads only the four APIs (rule 7), so they import no package of
// the facts or domain layers.
func uiPackages() []string { return []string{"internal/surfaces/view/web"} }

// ownershipLayerFaults holds each row of m to the check.
func ownershipLayerFaults(m ownershipMatrix) []string {
	var out []string
	for _, name := range m.order {
		id, _, _ := strings.Cut(name, " ")
		cells := map[string]string{}
		for j, c := range m.rows[name] {
			cells[m.columns[j]] = c
		}
		var local, server []string
		if cells[localOwner] == "O" || slices.ContainsFunc(localParts, func(c string) bool { return cells[c] == "O" }) {
			local = append(local, localOwner)
		}
		for _, c := range localOthers {
			if cells[c] == "O" {
				local = append(local, c)
			}
		}
		for _, c := range serverCols {
			if cells[c] == "O" {
				server = append(server, c)
			}
		}
		switch {
		case serverOnly[id] && len(local) > 0:
			out = append(out, fmt.Sprintf("%s is server-only (rule 6), and is owned at the Local layer by %s", name, strings.Join(local, " and ")))
		case !serverOnly[id] && len(local) == 0:
			out = append(out, fmt.Sprintf("%s has no owner at the Local layer: the CLI, or one of its parts, owns every domain there", name))
		case len(local) > 1:
			out = append(out, fmt.Sprintf("%s has two owners at the Local layer, %s: one owner per domain per layer", name, strings.Join(local, " and ")))
		}
		if len(server) > 1 {
			out = append(out, fmt.Sprintf("%s has two owners at the Server layer, %s: the desktop server is the image, an E", name, strings.Join(server, " and ")))
		}
		for _, col := range m.columns {
			if c := cells[col]; ownershipUIColumns[col] && c != "" && c != "C" {
				out = append(out, fmt.Sprintf("%s, column %q, holds %s: a UI column is only a client (rule 7)", name, col, c))
			}
		}
	}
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
				out = append(out, fmt.Sprintf("%s, the UI's Go side, imports %s (%s): the UI reads only the four APIs (rule 7)", rel, to, layerName[p.layer]))
			}
		}
	}
	slices.Sort(out)
	return out
}

// The ownership matrix keeps its check, and the page's Go side imports
// nothing the UI columns say it is a client of.
//
// What it costs when this fails: two deliverables own one domain at one
// layer, or a UI holds code of its own, and the reuse 7.9 promises is two
// copies that drift.
func TestOwnershipMatrixAgreesWithTheLayers(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "ownership.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	m, _ := parseOwnership(string(b)) // TestOwnershipParses reports the parse's own faults
	if len(m.order) == 0 {
		t.Fatal("the matrix has no rows, so this checked nothing")
	}
	module, imports := goImports(t)
	for _, f := range slices.Concat(ownershipLayerFaults(m), uiImportFaults(module, imports, legacy, uiPackages())) {
		t.Error(f)
	}
}

// The check, against planted matrices and imports: each fault 7.9 names
// reds, naming its row, and a matrix that keeps the rules passes.
func TestTheOwnershipCheckFindsEachFault(t *testing.T) {
	const head = "domain\tCLI\ttui\tServer image\tPhone\tDesktop server\tTemplates\n"
	for _, c := range []struct{ name, rows, want string }{
		{"the rules kept", "D1 roster\tO\tE\tO\tC\tE\t\nD17 hosting\tC\t\tO\t\tE\t\nD23 templates\tC\t\t\t\t\tO\n", ""},
		{"two Local owners", "D1 roster\tO\tO\tO\tC\tE\t\n", "D1 roster has two owners at the Local layer, CLI and tui"},
		{"no Local owner", "D2 policy\tC\t\tE\t\tE\t\n", "D2 policy has no owner at the Local layer"},
		{"two Server owners", "D5 accounts\tO\t\tO\t\tO\t\n", "D5 accounts has two owners at the Server layer, Server image and Desktop server"},
		{"an E in a UI column", "D9 change\tO\tE\tE\tE\tE\t\n", `D9 change, column "Phone", holds E`},
		{"an O in a UI column", "D10 the record\tO\tC\tO\tO\tE\t\n", `D10 the record, column "Phone", holds O`},
		{"a server-only domain owned at Local", "D17 hosting\tO\t\tO\t\tE\t\n", "D17 hosting is server-only (rule 6), and is owned at the Local layer by CLI"},
	} {
		m, _ := parseOwnership(head + c.rows)
		got := strings.Join(ownershipLayerFaults(m), "\n")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
		}
	}

	const mod = "example.com/skein"
	imports := map[string][]string{mod + "/internal/surfaces/view/web": {"embed", mod + "/internal/kernel/spec", mod + "/internal/facts/ledger", mod + "/internal/domain/state"}}
	got := uiImportFaults(mod, imports, nil, []string{"internal/surfaces/view/web", "internal/view/gone"})
	want := []string{
		"internal/surfaces/view/web, the UI's Go side, imports internal/domain/state (L3 domain): the UI reads only the four APIs (rule 7)",
		"internal/surfaces/view/web, the UI's Go side, imports internal/facts/ledger (L2 facts): the UI reads only the four APIs (rule 7)",
		"internal/view/gone is no package of the module: the UI's Go side moved, and uiPackages did not",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
