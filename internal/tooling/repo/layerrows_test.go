package repo

// The layers' access rules are depguard's rows in .golangci.yml, one per layer and
// one per adapter, rendered from the layer table (layerDirs, families, testdata/legacy and may), so
// the editor and the lint see the matrix the layer test holds. The imports against the grain
// are the lint's exclusions, one each, between "# layer baseline begin" and "end",
// which only shrink. The layer test stays the proof while the lint is report-only (scripts/lint,
// LINT_GATE): it holds the rows to the table, the rows to the matrix over every import the tree
// makes, and the exclusions to the imports against the grain, one for one.
//
// LAYER_ROWS=write go test -run TestTheDepguardRowsAreTheLayerTable ./internal/tooling/repo
// writes both blocks again: the rows from the table, the exclusions from their own "# a -> b" lines.

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// golangciPath is .golangci.yml, from this package's folder.
const golangciPath = "../../../.golangci.yml"

// readGolangci is .golangci.yml's text.
func readGolangci(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(golangciPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The markers of the two blocks this file renders, each a whole line but for its indent.
const (
	rowsBegin, rowsEnd         = "# layer rows begin", "# layer rows end"
	baselineBegin, baselineEnd = "# layer baseline begin", "# layer baseline end"
)

// layerDesc is what a layer's row says when it refuses an import.
func layerDesc(layer int) string {
	switch layer {
	case kernel:
		return "L0 kernel: it imports nothing of skein's outside it"
	case adapters:
		return "L1 adapter: it imports the kernel, the record schema and itself; another adapter's type comes through kernel/spec"
	case facts:
		return "L2 facts: a store imports the kernel, the record schema and other stores"
	case domain:
		return "L3 domain: it imports the kernel, the record schema and itself; a fact comes in as a value"
	case app:
		return "L4 application: it reaches an adapter through kernel/spec, never a surface"
	case surfaces:
		return "L5 surface: it renders what the application returns, no store, no adapter"
	case schemaLayer:
		return "the record schema: it imports the standard library and schema/ alone"
	}
	return ""
}

// A guardRow is one depguard row: the packages it holds, and those they may import. An entry is
// a path below the module, a whole folder ("internal/app") or, ending in "$", one package's own
// files ("internal/config$"), which is how a legacy package is named.
type guardRow struct {
	name  string
	at    place
	files []string
	allow []string
}

// entryOf is how a row names the package rel, at p: its layer's folder, its adapter's folder, or
// itself when legacy places it.
func entryOf(rel string, p place) string {
	for dir, layer := range layerDirs {
		if rel != dir && !strings.HasPrefix(rel, dir+"/") {
			continue
		}
		switch {
		case layer != adapters:
			return dir
		case p.adapter == "":
			return dir + "$"
		}
		return dir + "/" + p.adapter
	}
	return rel + "$"
}

// guardRows are the rows for packages, each a path below the module: one per layer, one per
// adapter, none for tooling and the binary, which may import any package and which no row allows.
func guardRows(packages []string, legacy map[string]place) []guardRow {
	byPlace := map[place]map[string]bool{}
	for _, rel := range packages {
		p, ok, _ := placeOf(rel, legacy)
		if !ok || p.layer == tooling || p.layer == binary {
			continue
		}
		if byPlace[p] == nil {
			byPlace[p] = map[string]bool{}
		}
		byPlace[p][entryOf(rel, p)] = true
	}
	places := make([]place, 0, len(byPlace))
	for p := range byPlace {
		places = append(places, p)
	}
	sort.Slice(places, func(i, j int) bool {
		if places[i].layer != places[j].layer {
			return places[i].layer < places[j].layer
		}
		return places[i].adapter < places[j].adapter
	})
	rows := make([]guardRow, 0, len(places))
	for _, p := range places {
		r := guardRow{at: p, files: slices.Sorted(maps.Keys(byPlace[p]))}
		r.name = "layer-" + strings.Fields(layerName[p.layer])[len(strings.Fields(layerName[p.layer]))-1]
		if p.layer == adapters {
			r.name = "adapter-" + strings.ReplaceAll(cmpOr(p.adapter, "root"), "/", "-")
		}
		allow := map[string]bool{}
		for _, q := range places {
			if may(p, q) {
				for e := range byPlace[q] {
					allow[e] = true
				}
			}
		}
		r.allow = slices.Sorted(maps.Keys(allow))
		rows = append(rows, r)
	}
	return rows
}

func cmpOr(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

// fileGlob is a row's files entry as depguard reads it.
func fileGlob(e string) string {
	if one, ok := strings.CutSuffix(e, "$"); ok {
		return "**/" + one + "/*.go"
	}
	return "**/" + e + "/**"
}

// renderRows is the rows block, between its markers, at depguard's rules indent.
func renderRows(module string, rows []guardRow, execPkgs []string) string {
	var b strings.Builder
	q := func(s string) string { return fmt.Sprintf("%q", s) }
	b.WriteString("        " + rowsBegin + "\n")
	for _, r := range rows {
		files := make([]string, 0, len(r.files)+1)
		for _, f := range r.files {
			files = append(files, q(fileGlob(f)))
		}
		files = append(files, q("!$test"))
		fmt.Fprintf(&b, "        %s:\n          list-mode: lax\n          files: [%s]\n", r.name, strings.Join(files, ", "))
		fmt.Fprintf(&b, "          deny:\n            - pkg: %s\n              desc: %s\n          allow:\n", module, q(layerDesc(r.at.layer)))
		for _, a := range r.allow {
			fmt.Fprintf(&b, "            - %s/%s\n", module, a)
		}
	}
	// R8: os/exec is imported only by the packages gate/runs.txt names, and those execUnread names.
	files := []string{q("$all"), q("!$test")}
	for _, p := range execPkgs {
		files = append(files, q("!"+fileGlob(p+"$")))
	}
	fmt.Fprintf(&b, "        os-exec:\n          list-mode: lax\n          files: [%s]\n", strings.Join(files, ", "))
	fmt.Fprintf(&b, "          deny:\n            - pkg: os/exec\n              desc: %s\n",
		q("R8: a program starts only from a package gate/runs.txt names, through its launcher or runtime (AGENTS.md)"))
	b.WriteString("        " + rowsEnd + "\n")
	return b.String()
}

// renderBaseline is the exclusions block for lines, each "importer -> imported" below internal/.
func renderBaseline(lines []string) string {
	var b strings.Builder
	b.WriteString("      " + baselineBegin + "\n")
	for _, l := range lines {
		from, to, _ := strings.Cut(l, " -> ")
		fmt.Fprintf(&b, "      # %s\n      - path: (^|/)internal/%s/[^/]+\\.go$\n        linters: [depguard]\n        text: %s' is not allowed\n",
			l, regexp.QuoteMeta(from), regexp.QuoteMeta("github.com/birdtable/skein/internal/"+to))
	}
	b.WriteString("      " + baselineEnd + "\n")
	return b.String()
}

// block is the text of cfg from the line holding begin to the line holding end, both whole, and
// where it starts and ends; ok is false when either marker is missing or out of order.
func block(cfg, begin, end string) (text string, from, to int, ok bool) {
	b := strings.Index(cfg, begin)
	e := strings.Index(cfg, end)
	if b < 0 || e < b {
		return "", 0, 0, false
	}
	from = strings.LastIndex(cfg[:b], "\n") + 1
	to = e + len(end) + 1
	return cfg[from:to], from, to, true
}

var baselineLine = regexp.MustCompile(`(?m)^\s*# (\S+ -> \S+)$`)

// baselineOf is every "importer -> imported" line of the baseline block.
func baselineOf(text string) []string {
	var out []string
	for _, m := range baselineLine.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// readBaseline is the baseline block's lines from .golangci.yml, and a fault when the block is
// missing or is not the rendering of its own lines.
func readBaseline(cfg string) (lines, faults []string) {
	text, _, _, ok := block(cfg, baselineBegin, baselineEnd)
	if !ok {
		return nil, []string{fmt.Sprintf(".golangci.yml holds no %q ... %q block in its exclusions", baselineBegin, baselineEnd)}
	}
	lines = baselineOf(text)
	if text != renderBaseline(lines) {
		faults = append(faults, ".golangci.yml's layer baseline is not the rendering of its own \"# a -> b\" lines: "+writeHint)
	}
	return lines, faults
}

const writeHint = "run LAYER_ROWS=write go test -run TestTheDepguardRowsAreTheLayerTable ./internal/tooling/repo"

// inPrefixList is depguard v2.2.1's strInPrefixList, as it is: list sorted, the one entry that
// sorts just at or before s decides, "$" at an entry's end asks for s itself.
func inPrefixList(s string, list []string) bool {
	i := sort.Search(len(list), func(i int) bool { return strings.TrimRight(list[i], "$") > s }) - 1
	if i < 0 {
		return false
	}
	e := list[i]
	if e[len(e)-1] == '$' {
		return s == e[:len(e)-1]
	}
	if !strings.ContainsAny(e, "./") && strings.ContainsRune(s, '.') {
		return false
	}
	return strings.HasPrefix(s, e)
}

// laxAllows is a lax row's answer for imp, as depguard v2.2.1 gives it: the deny of the module
// lifted by a longer allow entry that holds imp.
func laxAllows(module string, r guardRow, imp string) bool {
	allow := make([]string, 0, len(r.allow))
	for _, a := range r.allow {
		allow = append(allow, module+"/"+a)
	}
	sort.Strings(allow)
	if !inPrefixList(imp, []string{module}) {
		return true
	}
	return inPrefixList(imp, allow)
}

// rowFaults is each import of imports whose answer from rows is not may's: the rows and the
// matrix disagree.
func rowFaults(module string, imports map[string][]string, legacy map[string]place, rows []guardRow) []string {
	rel := func(p string) string { return strings.TrimPrefix(strings.TrimPrefix(p, module), "/") }
	byPlace := map[place]guardRow{}
	for _, r := range rows {
		byPlace[r.at] = r
	}
	var out []string
	for pkg, deps := range imports {
		from, ok, _ := placeOf(rel(pkg), legacy)
		r, held := byPlace[from]
		if !ok || !held {
			continue
		}
		for _, d := range deps {
			if !strings.HasPrefix(d, module+"/") {
				continue
			}
			to, ok, _ := placeOf(rel(d), legacy)
			if !ok {
				continue
			}
			if got, want := laxAllows(module, r, d), may(from, to); got != want {
				out = append(out, fmt.Sprintf("%s imports %s: depguard's row %s says allowed=%v, the layers' matrix %v", rel(pkg), rel(d), r.name, got, want))
			}
		}
	}
	slices.Sort(out)
	return out
}

// rowsFor is the rows of the tree's own packages.
func rowsFor(module string, imports map[string][]string) []guardRow {
	pkgs := make([]string, 0, len(imports))
	for p := range imports {
		pkgs = append(pkgs, strings.TrimPrefix(strings.TrimPrefix(p, module), "/"))
	}
	return guardRows(pkgs, legacy)
}

// What it costs when this fails: the lint and the editor hold a matrix the layer test does not,
// so an import the lint lets through fails only at the push, or one it refuses is allowed; or a
// row of depguard's is written by hand and drifts from the table.
func TestTheDepguardRowsAreTheLayerTable(t *testing.T) { //nolint:paralleltest // serial: LAYER_ROWS=write rewrites .golangci.yml, which the package's parallel tests read
	module, imports := goImports(t)
	cfg := readGolangci(t)
	rows := rowsFor(module, imports)
	if len(rows) < 10 {
		t.Fatalf("rendered %d rows, so the table was not read as this test thinks", len(rows))
	}
	want := renderRows(module, rows, execPackages(t))
	have, from, to, ok := block(cfg, rowsBegin, rowsEnd)
	if !ok {
		t.Fatalf(".golangci.yml holds no %q ... %q block in depguard's rules", rowsBegin, rowsEnd)
	}
	base, bfrom, bto, bok := block(cfg, baselineBegin, baselineEnd)
	if os.Getenv("LAYER_ROWS") == "write" {
		if !bok || bfrom < to {
			t.Fatal("the layer baseline block must follow the rows block")
		}
		out := cfg[:from] + want + cfg[to:bfrom] + renderBaseline(baselineOf(base)) + cfg[bto:]
		if err := os.WriteFile(golangciPath, []byte(out), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Log("wrote .golangci.yml's layer rows and baseline")
		return
	}
	if have != want {
		t.Errorf(".golangci.yml's layer rows are not the layer table's: %s", writeHint)
	}
	for _, f := range rowFaults(module, imports, legacy, rows) {
		t.Error(f)
	}
}

// The rows against a planted tree: a domain package importing an application package is refused,
// the application importing the domain is not, an adapter importing another adapter is refused and
// its own sub-package is not, and two legacy packages, one inside the other's folder in another
// layer, are each held to their own layer.
func TestTheDepguardRowsRefuseAPlantedImport(t *testing.T) {
	t.Parallel()
	const m = "example.com/skein"
	leg := map[string]place{
		"internal/view":      {surfaces, ""},
		"internal/view/read": {app, ""},
		"internal/machine":   {adapters, "machine"},
	}
	pkgs := []string{"internal/kernel/spec", "internal/domain/state", "internal/app/observe", "internal/view", "internal/view/read",
		"internal/machine", "internal/adapters/machine", "internal/adapters/proc", "internal/adapters/runtime/claude",
		"internal/adapters/runtime/claude/read", "internal/adapters/launcher/tmux", "internal/tooling/clitest", "cmd/skein", "schema/record"}
	rows := guardRows(pkgs, leg)
	imports := map[string][]string{
		m + "/internal/domain/state":            {m + "/internal/app/observe", m + "/internal/kernel/spec", m + "/schema/record"},
		m + "/internal/app/observe":             {m + "/internal/domain/state", m + "/internal/view"},
		m + "/internal/view":                    {m + "/internal/view/read", m + "/internal/adapters/proc"},
		m + "/internal/view/read":               {m + "/internal/view"},
		m + "/internal/adapters/runtime/claude": {m + "/internal/adapters/runtime/claude/read", m + "/internal/adapters/launcher/tmux", m + "/internal/tooling/clitest"},
		m + "/internal/adapters/machine":        {m + "/internal/machine"},
		m + "/internal/kernel/spec":             {m + "/schema/record"},
	}
	var refused []string
	for pkg, deps := range imports {
		from, _, _ := placeOf(strings.TrimPrefix(pkg, m+"/"), leg)
		for _, r := range rows {
			if r.at != from {
				continue
			}
			for _, d := range deps {
				if !laxAllows(m, r, d) {
					refused = append(refused, strings.TrimPrefix(pkg, m+"/internal/")+" -> "+strings.TrimPrefix(strings.TrimPrefix(d, m+"/"), "internal/"))
				}
			}
		}
	}
	slices.Sort(refused)
	want := []string{"adapters/runtime/claude -> adapters/launcher/tmux", "adapters/runtime/claude -> tooling/clitest",
		"app/observe -> view", "domain/state -> app/observe", "kernel/spec -> schema/record", "view -> adapters/proc", "view/read -> view"}
	if !slices.Equal(refused, want) {
		t.Errorf("refused:\n%s\nwant:\n%s", strings.Join(refused, "\n"), strings.Join(want, "\n"))
	}
	if f := rowFaults(m, imports, leg, rows); len(f) > 0 {
		t.Errorf("the rows and the matrix disagree:\n%s", strings.Join(f, "\n"))
	}
	text := renderRows(m, rows, []string{"internal/adapters/proc"})
	for _, s := range []string{`files: ["**/internal/view/*.go", "!$test"]`, `"**/internal/view/read/*.go"`,
		"            - example.com/skein/internal/view/read$\n", `"!**/internal/adapters/proc/*.go"`} {
		if !strings.Contains(text, s) {
			t.Errorf("the rendered rows hold no %s:\n%s", s, text)
		}
	}
}

// The baseline block reads back the lines it was rendered from, and a hand edit to an exclusion,
// one that no longer matches its line, is refused.
func TestTheLayerBaselineIsItsOwnLines(t *testing.T) {
	t.Parallel()
	lines := []string{"cli/cmd -> accounts", "view/read -> adapters/proc"}
	cfg := "x:\n" + renderBaseline(lines) + "y:\n"
	got, faults := readBaseline(cfg)
	if !slices.Equal(got, lines) || len(faults) > 0 {
		t.Errorf("read %v, %v", got, faults)
	}
	if !strings.Contains(cfg, `text: github\.com/birdtable/skein/internal/adapters/proc' is not allowed`) {
		t.Errorf("the exclusion does not match depguard's message for the import:\n%s", cfg)
	}
	if _, faults := readBaseline(strings.Replace(cfg, `internal/accounts'`, `internal/account'`, 1)); len(faults) != 1 {
		t.Errorf("a hand-edited exclusion was not refused: %v", faults)
	}
	if _, faults := readBaseline("x:\n"); len(faults) != 1 {
		t.Errorf("a missing block was not refused: %v", faults)
	}
}
