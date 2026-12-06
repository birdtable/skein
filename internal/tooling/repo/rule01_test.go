package repo

// Hard rule 1: what a domain keeps private, under
// internal/domain/<a>/internal/, is imported only from within that domain,
// and a domain's contract package, internal/domain/<a>/contract, imports
// only the kernel of skein's own packages. Go's internal rule refuses the
// first at compile time; this holds it over the folder shape all the same,
// and holds the second, which nothing else does.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 1, Name: "a domain's inside stays in it, and a contract imports only the kernel", Holds: rule01Holds, Planted: rule01Planted})
}

var (
	// contractPkg is a domain's contract package, or one below it.
	contractPkg = regexp.MustCompile(`^internal/domain/[^/]+/contract(/|$)`)
	// domainInside is a package a domain keeps to itself, and the domain.
	domainInside = regexp.MustCompile(`^internal/domain/([^/]+)/internal(/|$)`)
)

// rule01Faults is what imports, path to its non-test imports, breaks of
// rule 1: an import of a domain's inside from outside it, and a contract's
// import of one of skein's packages outside the kernel. Imports from
// outside the module (the standard library, the owner's other modules) are not skein's
// layers' to judge.
func rule01Faults(module string, imports map[string][]string) []string {
	rel := func(p string) string { return strings.TrimPrefix(strings.TrimPrefix(p, module), "/") }
	var out []string
	for pkg, deps := range imports {
		from := rel(pkg)
		for _, d := range deps {
			if !strings.HasPrefix(d, module+"/") {
				continue
			}
			to := rel(d)
			if m := domainInside.FindStringSubmatch(to); m != nil && !strings.HasPrefix(from+"/", "internal/domain/"+m[1]+"/") {
				out = append(out, fmt.Sprintf("%s imports %s, which domain %s keeps to itself (hard rule 1)", from, to, m[1]))
			}
			if contractPkg.MatchString(from) && to != "internal/kernel" && !strings.HasPrefix(to, "internal/kernel/") {
				out = append(out, fmt.Sprintf("%s is a contract and imports %s: a contract imports only internal/kernel (hard rule 1)", from, to))
			}
		}
	}
	slices.Sort(out)
	return out
}

// rule01Holds is rule 1 over the real tree.
func rule01Holds(t *testing.T) []string {
	module, imports := goImports(t)
	return rule01Faults(module, imports)
}

// rule01Planted is rule 1 over a module in which a contract imports the
// ledger and an application reaches inside a domain.
func rule01Planted(*testing.T) []string {
	const m = "example.com/skein"
	return rule01Faults(m, map[string][]string{
		m + "/internal/domain/words/contract":      {m + "/internal/kernel/spec", m + "/internal/facts/ledger"},
		m + "/internal/app/report":                 {m + "/internal/domain/words/internal/scan"},
		m + "/internal/domain/words":               {m + "/internal/domain/words/internal/scan"},
		m + "/internal/domain/words/internal/scan": nil,
		m + "/internal/domain/state/contract":      {"strings", m + "/internal/kernel"},
	})
}

// Rule 1 holds on the tree, every contract imports only the
// kernel, and its check reds a contract that imports the ledger and an
// application that reaches inside a domain, naming each, while the domain's
// own import of its inside, and a contract's of the kernel and the
// standard library, pass.
//
// What it costs when this fails: a domain's contract drags a store or an
// adapter into every package that names the domain, and a domain's private
// code becomes another's dependency.
func TestRule01(t *testing.T) {
	for _, f := range rule01Holds(t) {
		t.Error(f)
	}
	module, imports := goImports(t)
	contracts := 0
	for pkg := range imports {
		if contractPkg.MatchString(strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")) {
			contracts++
		}
	}
	if contracts == 0 {
		t.Error("the tree has no internal/domain/*/contract package, so the contract half held nothing")
	}
	want := []string{
		"internal/app/report imports internal/domain/words/internal/scan, which domain words keeps to itself (hard rule 1)",
		"internal/domain/words/contract is a contract and imports internal/facts/ledger: a contract imports only internal/kernel (hard rule 1)",
	}
	if got := rule01Planted(t); !slices.Equal(got, want) {
		t.Errorf("found:\n%q\nwant:\n%q", got, want)
	}
}
