package repo

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// catalogueFile is the domain catalogue: one row per domain that has code in the tree, with the app
// it belongs to, the part of that app it is within (empty for an app of one part), its class, and,
// for a domain merged into others, the ids it was merged into. A domain gets its row in the change
// that adds its first code.
const catalogueFile = "internal/tooling/repo/testdata/domains.tsv"

// catalogueHeader is the catalogue's first line, its columns in order.
const catalogueHeader = "id\tapp\twithin\tclass\tmerged_into"

// catalogueRow is one row of the catalogue.
type catalogueRow struct {
	id, app, within, class string
	mergedInto             []string
}

// catalogueApps is each id's prefix, the app its domains belong to and the part of it they are
// within. "" is a domain of the whole app; HOST's adapters are a part of their own.
func catalogueApps() map[string]catalogueApp {
	return map[string]catalogueApp{
		"CLI":  {"Skein CLI", []string{"commands"}},
		"HOOK": {"Skein CLI", []string{"hook"}},
		"TUI":  {"Skein CLI", []string{"terminal app"}},
		"HOST": {"Skein Engine", []string{"Host", "adapters"}},
		"ORCH": {"Skein Engine", []string{"Orchestrator"}},
		"WEB":  {"Skein Web", []string{""}},
		"DESK": {"Skein Desktop", []string{"", "menu bar icon", "window"}},
		"SRV":  {"Skein Server", []string{""}},
		"MOB":  {"Skein Mobile", []string{""}},
	}
}

// catalogueApp is the app an id's prefix belongs to and the parts of it its domains may be within.
type catalogueApp struct {
	app    string
	within []string
}

// catalogueClasses is every class a domain may have.
func catalogueClasses() []string { return []string{"core", "supporting", "generic"} }

// catalogueID is an id: an app's prefix and a number from 1, with no leading zero.
var catalogueID = regexp.MustCompile(`^([A-Z]+)-[1-9][0-9]*$`)

// parseCatalogue reads the catalogue's text: its rows in order, and each fault of its shape. A row
// is whole only when its id is new and of a known prefix, its app and part are the prefix's, its
// class is one of the three, and each id it was merged into is a row of its own not merged itself.
func parseCatalogue(text string) ([]catalogueRow, []string) {
	var rows []catalogueRow
	var faults []string
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if lines[0] != catalogueHeader {
		return nil, []string{fmt.Sprintf("the first line is %q, want %q", lines[0], catalogueHeader)}
	}
	seen := map[string]bool{}
	for n, l := range lines[1:] {
		at := fmt.Sprintf("line %d", n+2)
		f := strings.Split(l, "\t")
		if len(f) != 5 {
			faults = append(faults, fmt.Sprintf("%s has %d columns, want 5: %q", at, len(f), l))
			continue
		}
		d := catalogueRow{id: f[0], app: f[1], within: f[2], class: f[3], mergedInto: strings.Fields(f[4])}
		m := catalogueID.FindStringSubmatch(d.id)
		kind, known := catalogueApp{}, false
		if m != nil {
			kind, known = catalogueApps()[m[1]]
		}
		switch {
		case !known:
			faults = append(faults, fmt.Sprintf("%s: %q is not an id of a known app's prefix", at, d.id))
		case d.app != kind.app:
			faults = append(faults, fmt.Sprintf("%s: %s is in %q, and its prefix is %q's", at, d.id, d.app, kind.app))
		case !slices.Contains(kind.within, d.within):
			faults = append(faults, fmt.Sprintf("%s: %s is within %q, want one of %q", at, d.id, d.within, kind.within))
		}
		if seen[d.id] {
			faults = append(faults, fmt.Sprintf("%s: %s has a row already", at, d.id))
		}
		seen[d.id] = true
		if !slices.Contains(catalogueClasses(), d.class) {
			faults = append(faults, fmt.Sprintf("%s: %s's class is %q, want one of %q", at, d.id, d.class, catalogueClasses()))
		}
		rows = append(rows, d)
	}
	merged := map[string]bool{}
	for _, d := range rows {
		merged[d.id] = len(d.mergedInto) > 0
	}
	for _, d := range rows {
		for _, into := range d.mergedInto {
			if into == d.id || !seen[into] || merged[into] {
				faults = append(faults, fmt.Sprintf("%s is merged into %s, which is not a row of its own that stands", d.id, into))
			}
		}
	}
	return rows, faults
}

// readCatalogue is the catalogue's rows, the test failed at once if its shape is not whole.
func readCatalogue(t *testing.T) []catalogueRow {
	t.Helper()
	rows, faults := parseCatalogue(readRepoFile(t, catalogueFile))
	if len(faults) > 0 {
		t.Fatalf("%s:\n%s", catalogueFile, strings.Join(faults, "\n"))
	}
	return rows
}

// The domain catalogue is data the tests read: each row a domain with code in the tree, of a known
// app and part, one of three classes, and merged only into rows that stand. The test reports how
// many domains each app has; the walls between them are held by later tests. The plants: a row
// with a column missing, an id twice, an id of no app, an app not its prefix's, a part not its
// app's, a class not one of the three, a merge into a row not there, and another header.
//
// What it costs when this fails: a test that holds the code to the map reads a domain wrongly, or
// one that is not there, and holds nothing.
func TestTheDomainCatalogueIsWhole(t *testing.T) {
	t.Parallel()
	rows := readCatalogue(t)
	count := map[string]int{}
	for _, d := range rows {
		if len(d.mergedInto) == 0 {
			count[d.app]++
		}
	}
	apps := make([]string, 0, len(count))
	for app, n := range count {
		apps = append(apps, fmt.Sprintf("%s %d", app, n))
	}
	slices.Sort(apps)
	t.Logf("%s: %d domains with code: %s", catalogueFile, len(rows), strings.Join(apps, ", "))

	head := catalogueHeader + "\n"
	for _, plant := range []struct{ name, text, want string }{
		{"a column missing", head + "CLI-1\tSkein CLI\tcommands\tcore\n", "has 4 columns"},
		{"an id twice", head + "CLI-1\tSkein CLI\tcommands\tcore\t\nCLI-1\tSkein CLI\tcommands\tcore\t\n", "has a row already"},
		{"an id of no app", head + "API-1\tSkein CLI\tcommands\tcore\t\n", "not an id of a known app's prefix"},
		{"a leading zero", head + "CLI-01\tSkein CLI\tcommands\tcore\t\n", "not an id of a known app's prefix"},
		{"another app", head + "ORCH-1\tSkein CLI\tOrchestrator\tcore\t\n", `its prefix is "Skein Engine"'s`},
		{"another part", head + "HOOK-1\tSkein CLI\tcommands\tcore\t\n", "is within \"commands\""},
		{"another class", head + "CLI-1\tSkein CLI\tcommands\tcentral\t\n", `class is "central"`},
		{"a merge into nothing", head + "MOB-3\tSkein Mobile\t\tsupporting\tWEB-1\n", "merged into WEB-1"},
		{"a merge into a merged row", head + "WEB-1\tSkein Web\t\tsupporting\tWEB-2\nWEB-2\tSkein Web\t\tsupporting\tWEB-1\n", "merged into WEB-1"},
		{"another header", "id\tapp\tclass\n", "the first line is"},
	} {
		if _, got := parseCatalogue(plant.text); !strings.Contains(strings.Join(got, "\n"), plant.want) {
			t.Errorf("the plant %s passed: %q, want a fault naming %q", plant.name, got, plant.want)
		}
	}
	if _, got := parseCatalogue(head + "MOB-3\tSkein Mobile\t\tsupporting\tWEB-1 WEB-2\nWEB-1\tSkein Web\t\tsupporting\t\nWEB-2\tSkein Web\t\tgeneric\t\n"); len(got) > 0 {
		t.Errorf("a row merged into two that stand is whole, and got %q", got)
	}
}
