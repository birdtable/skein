package repo

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// 7.7 rule 1: a domain's contract package (internal/domain/<d>/contract)
// is what other packages import of the domain, so it imports only the
// standard library and internal/kernel. Every contract the tree holds is
// read, and so is a planted one that imports another domain, which must be
// found.
//
// What it costs when this fails: a contract pulls another domain's inside
// along with it, and every importer of the contract is tied to that domain
// as well.
func TestAContractImportsOnlyTheKernel(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	module, imports := listImports(t, filepath.Join(root, "internal", "domain", "..."))
	isContract := regexp.MustCompile(`/internal/domain/[^/]+/contract$`).MatchString
	for _, f := range contractFaults(module, imports, isContract) {
		t.Error(f)
	}

	_, planted := listImports(t, "./testdata/contract/bad") // ./ keeps it a folder, not a std path
	got := contractFaults(module, planted, func(string) bool { return true })
	if len(got) != 1 || !strings.Contains(got[0], "imports "+module+"/internal/domain/state") {
		t.Errorf("the planted contract: %q, want one fault naming internal/domain/state", got)
	}
}

// contractFaults is every import of a package in imports that is a
// contract that is neither the standard library nor below module's
// internal/kernel, sorted.
func contractFaults(module string, imports map[string][]string, contract func(pkg string) bool) []string {
	var out []string
	for pkg, deps := range imports {
		if !contract(pkg) {
			continue
		}
		for _, d := range deps {
			first, _, _ := strings.Cut(d, "/")
			if !strings.Contains(first, ".") || d == module+"/internal/kernel" || strings.HasPrefix(d, module+"/internal/kernel/") {
				continue
			}
			out = append(out, strings.TrimPrefix(pkg, module+"/")+" imports "+d+": a contract imports only the standard library and internal/kernel (7.7 rule 1)")
		}
	}
	slices.Sort(out)
	return out
}
