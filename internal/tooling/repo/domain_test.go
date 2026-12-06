package repo

// Every package has one domain, so a push's
// tests can be chosen by the domains it touches. The map is a folder of one
// file per package, testdata/domain/<path>.txt, the package's path below
// the module with its slashes hyphens (domainFile), and its one line the package's path
// below the module and its domain: D1 to D30, or X for what crosses them.
// One file per package and not one table, so two tickets that each add a
// package collide on nothing (#837).

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// isDomain is whether id names a domain.
func isDomain(id string) bool {
	if id == "X" {
		return true
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, "D"))
	return strings.HasPrefix(id, "D") && err == nil && n >= 1 && n <= 30 && id == "D"+strconv.Itoa(n)
}

// readDomains is the map in dir, package to domain, and what is wrong with
// it: a file that is not one line of a path and one domain, or whose name
// is not its path's.
func readDomains(dir string) (map[string]string, []string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, []string{err.Error()}
	}
	out := map[string]string{}
	var faults []string
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			faults = append(faults, fmt.Sprintf("%s is no domain file: one <package>.txt per package", p))
			continue
		}
		line, bad := shardLine(p)
		if bad != nil {
			faults = append(faults, bad...)
			continue
		}
		f := strings.Fields(line)
		switch {
		case len(f) < 2:
			faults = append(faults, fmt.Sprintf("%s: %q names no domain: \"<package> <domain>\"", p, line))
		case len(f) > 2:
			faults = append(faults, fmt.Sprintf("%s: %s names %d domains, %s: a package has one", p, f[0], len(f)-1, strings.Join(f[1:], " ")))
		case !isDomain(f[1]):
			faults = append(faults, fmt.Sprintf("%s: %s names %s, which is no domain: D1 to D30, or X", p, f[0], f[1]))
		case domainFile(f[0]) != e.Name():
			faults = append(faults, fmt.Sprintf("%s holds %s, whose file is %s", p, f[0], domainFile(f[0])))
		default:
			out[f[0]] = f[1]
		}
	}
	return out, faults
}

// domainFaults holds the map against the module's packages: a package with
// no file, and a file with no package.
func domainFaults(module string, pkgs map[string][]string, domains map[string]string) []string {
	var faults []string
	have := map[string]bool{}
	for pkg := range pkgs {
		rel := strings.TrimPrefix(pkg, module+"/")
		have[rel] = true
		if _, ok := domains[rel]; !ok {
			faults = append(faults, fmt.Sprintf("%s has no domain: write testdata/domain/%s with its line, \"%s D<n>\"", rel, domainFile(rel), rel))
		}
	}
	for rel := range domains {
		if !have[rel] {
			faults = append(faults, fmt.Sprintf("testdata/domain/%s names %s, which is no package of the module: delete it", domainFile(rel), rel))
		}
	}
	return faults
}

func TestEveryPackageHasOneDomain(t *testing.T) {
	t.Parallel()
	module, pkgs := goImports(t)
	domains, faults := readDomains(filepath.Join("testdata", "domain"))
	faults = append(faults, domainFaults(module, pkgs, domains)...)
	sort.Strings(faults)
	for _, f := range faults {
		t.Error(f)
	}
}

// The checks themselves, over a map made up here, so each refusal is seen
// to fire.
func TestDomainMapRefuses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("internal-gitread.txt", "internal/gitread D1\n")
	write("internal-brief.txt", "internal/brief D6 D25\n")
	write("internal-hook.txt", "internal/hook D31\n")
	write("internal-talk.txt", "internal/talk\n")
	write("internal-watch.txt", "internal/notify D27\n")
	write("internal-gone.txt", "internal/gone X\n")
	domains, faults := readDomains(dir)
	pkgs := map[string][]string{
		"m/internal/gitread": nil, "m/internal/brief": nil, "m/internal/hook": nil,
		"m/internal/talk": nil, "m/internal/watch": nil, "m/internal/view": nil,
	}
	faults = append(faults, domainFaults("m", pkgs, domains)...)
	all := strings.Join(faults, "\n")
	for _, want := range []string{
		"internal/brief names 2 domains, D6 D25",
		"internal/hook names D31, which is no domain",
		`"internal/talk" names no domain`,
		"watch.txt holds internal/notify, whose file is internal-notify.txt",
		"testdata/domain/internal-gone.txt names internal/gone, which is no package",
		"internal/view has no domain",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no fault says %q; the faults:\n%s", want, all)
		}
	}
	if strings.Contains(all, "internal/gitread has") {
		t.Errorf("internal/gitread is mapped and still faulted:\n%s", all)
	}
}

// domainFile is the file a package's line is in: its path below the
// module, its slashes hyphens.
func domainFile(rel string) string {
	return strings.ReplaceAll(rel, "/", "-") + ".txt"
}
