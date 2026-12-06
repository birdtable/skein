package repo

// Dependencies point down, and the layers are numbered. A
// package's layer is its directory, internal/<layer>/<package>, and what a
// layer may import is the access rules' matrix. A package not moved
// takes its layer from legacy, testdata/legacy, which only shrinks as the
// moves land: one file per package, legacy/<package>.txt,
// a slash in a path a hyphen in the name, and a file that holds no line, or
// two, is refused.
//
// The matrix is depguard's rows in .golangci.yml, rendered from this table
// (layerrows_test.go), and the imports against the grain today are the
// lint's exclusions there, between "# layer baseline begin" and "end", which
// only shrink: an import not in them fails, and so does one no import makes
// any more.
//
// A test file may import what it likes: the matrix is over the code that
// ships.
//
// schema/, the record schema, is a package of the one module outside the
// layers, folded in without crossing their boundaries: it imports nothing
// of skein's outside schema/, and every layer above the kernel may import
// it, as it is the line between them.

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The layers, by number; tooling is outside them and cmd is the binary.
const (
	kernel = iota
	adapters
	facts
	domain
	app
	surfaces
	tooling
	binary
	schemaLayer
)

var layerName = [...]string{"L0 kernel", "L1 adapters", "L2 facts", "L3 domain", "L4 application", "L5 surfaces", "tooling", "the binary", "the record schema"}

// layerDirs are the directories that are a layer, below the module.
var layerDirs = map[string]int{
	"internal/kernel": kernel, "internal/adapters": adapters, "internal/facts": facts,
	"internal/domain": domain, "internal/app": app, "internal/surfaces": surfaces,
	"internal/tooling": tooling, "cmd": binary, "schema": schemaLayer,
}

// families are the adapter directories that hold one adapter per child:
// adapters/launcher/tmux and adapters/launcher/superset are two.
var families = []string{"runtime", "launcher", "service", "forge"}

// A place is a package's layer and, in L1, which adapter it is part of.
type place struct {
	layer   int
	adapter string
}

// legacy places each package not moved into its layer, by its path
// below the module, read from testdata/legacy: one file per package, its
// one line the path, the layer and, in L1, the adapter. Each move deletes
// its packages' files. legacyFaults are what reading it found, which the
// layers test reports.
var legacy, legacyFaults = readLegacy(filepath.Join("testdata", "legacy"))

// layerByName is a layer as testdata/legacy names it.
var layerByName = map[string]int{"kernel": kernel, "adapters": adapters, "facts": facts, "domain": domain, "app": app, "surfaces": surfaces}

// shardName is the file a path's line is in: below internal/, its slashes
// hyphens.
func shardName(p string) string {
	return strings.ReplaceAll(strings.TrimPrefix(p, "internal/"), "/", "-") + ".txt"
}

// shardLine is the one line of the shard file at path, and what is wrong
// with it: no line, or more than one. Blank lines and # comments are not
// lines.
func shardLine(path string) (string, []string) {
	b, err := os.ReadFile(path) //nolint:gosec // a tracked file of the repo
	if err != nil {
		return "", []string{err.Error()}
	}
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	switch len(lines) {
	case 0:
		return "", []string{fmt.Sprintf("%s holds no line: delete the file, the folder only shrinks", path)}
	case 1:
		return lines[0], nil
	}
	return "", []string{fmt.Sprintf("%s holds %d lines, %s among them: one line to a file, each in its own", path, len(lines), strings.Join(lines[1:], ", "))}
}

// readLegacy reads every file of dir as a legacy entry.
func readLegacy(dir string) (map[string]place, []string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, []string{err.Error()}
	}
	out := map[string]place{}
	var faults []string
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			faults = append(faults, fmt.Sprintf("%s is no legacy file: one <package>.txt per package", p))
			continue
		}
		line, bad := shardLine(p)
		if bad != nil {
			faults = append(faults, bad...)
			continue
		}
		f := strings.Fields(line)
		layer, ok := 0, false
		if len(f) == 2 || len(f) == 3 {
			layer, ok = layerByName[f[1]]
		}
		switch {
		case !ok || (len(f) == 3) != (layer == adapters) || !strings.HasPrefix(f[0], "internal/"):
			faults = append(faults, fmt.Sprintf("%s: %q is not \"internal/<path> <layer> [adapter]\", the adapter for L1 alone", p, line))
		case shardName(f[0]) != e.Name():
			faults = append(faults, fmt.Sprintf("%s holds %s, whose file is %s", p, f[0], shardName(f[0])))
		default:
			pl := place{layer: layer}
			if len(f) == 3 {
				pl.adapter = f[2]
			}
			out[f[0]] = pl
		}
	}
	return out, faults
}

// placeOf is where rel sits: by its directory, or by legacy. ok is false
// for a package in neither, and both is true for one in both.
func placeOf(rel string, legacy map[string]place) (p place, ok, both bool) {
	l, inLegacy := legacy[rel]
	for dir, layer := range layerDirs {
		below, isBelow := strings.CutPrefix(rel, dir+"/")
		if rel != dir && !isBelow {
			continue
		}
		p = place{layer: layer}
		if layer == adapters && below != "" {
			parts := strings.Split(below, "/")
			p.adapter = parts[0]
			if slices.Contains(families, parts[0]) && len(parts) > 1 {
				p.adapter = parts[0] + "/" + parts[1]
			}
		}
		return p, true, inLegacy
	}
	return l, inLegacy, false
}

// may is the access rules' matrix: whether a package at from may import
// one at to.
func may(from, to place) bool {
	switch {
	case from.layer == binary, from.layer == tooling:
		return true
	case from.layer == schemaLayer:
		return to.layer == schemaLayer
	case to.layer == schemaLayer:
		return from.layer != kernel
	case to.layer == tooling, to.layer == binary:
		return false
	case to.layer == kernel:
		return true
	case from.layer == adapters && to.layer == adapters:
		return from.adapter == to.adapter
	case from.layer == to.layer:
		return true
	case from.layer == surfaces:
		return to.layer == app || to.layer == domain
	case from.layer == app:
		return to.layer == domain || to.layer == facts
	}
	return false
}

// layerFaults is what the downward rule finds in imports, path to its non-test imports:
// each package in no layer or in two, each import against the grain that
// baseline does not hold, each line of baseline no import makes, and each
// legacy entry no package has. against is every import against the grain,
// as baseline writes it.
func layerFaults(module string, imports map[string][]string, legacy map[string]place, baseline []string) (faults, against []string) {
	rel := func(p string) string { return strings.TrimPrefix(strings.TrimPrefix(p, module), "/") }
	short := func(r string) string { return strings.TrimPrefix(r, "internal/") }
	held := map[string]bool{}
	for _, l := range baseline {
		held[l] = false
	}
	for pkg := range imports {
		r := rel(pkg)
		if _, ok, both := placeOf(r, legacy); !ok {
			faults = append(faults, fmt.Sprintf("%s is in no layer: put it under internal/<layer>/, since the structure enforces the layers", r))
		} else if both {
			faults = append(faults, fmt.Sprintf("%s is in a layer's directory and in legacy: delete testdata/legacy/%s", r, shardName(r)))
		}
	}
	for r := range legacy {
		if _, ok := imports[module+"/"+r]; !ok {
			faults = append(faults, fmt.Sprintf("testdata/legacy/%s places %s, which is no package now: delete the file", shardName(r), r))
		}
	}
	for pkg, deps := range imports {
		from, ok, _ := placeOf(rel(pkg), legacy)
		if !ok {
			continue
		}
		for _, d := range deps {
			if !strings.HasPrefix(d, module+"/") {
				continue
			}
			to, ok, _ := placeOf(rel(d), legacy)
			if !ok || may(from, to) {
				continue
			}
			line := short(rel(pkg)) + " -> " + short(rel(d))
			against = append(against, line)
			if _, ok := held[line]; ok {
				held[line] = true
				continue
			}
			faults = append(faults, fmt.Sprintf("%s (%s) imports %s (%s), against the layers' access rules: take what it needs through %s",
				rel(pkg), layerName[from.layer], rel(d), layerName[to.layer], through(from, to)))
		}
	}
	for l, seen := range held {
		if !seen {
			faults = append(faults, fmt.Sprintf(".golangci.yml's layer baseline holds %s, which no import makes now: delete its exclusion, the baseline only shrinks", l))
		}
	}
	slices.Sort(faults)
	slices.Sort(against)
	return faults, against
}

// through says where a forbidden import's need goes instead.
func through(from, to place) string {
	switch {
	case from.layer == schemaLayer:
		return "the standard library, since the schema imports nothing of skein's outside schema/"
	case to.layer == schemaLayer:
		return "a value handed down, since the kernel imports nothing of skein's outside it"
	case to.layer == tooling:
		return "a test file: tooling is for tests"
	case from.layer == adapters && to.layer == adapters:
		return "a type in kernel/spec, since an adapter stands alone"
	case to.layer == adapters:
		return "an interface in kernel/spec that cmd/skein registers"
	case from.layer == surfaces:
		return "an application package"
	case to.layer > from.layer:
		return "a value handed down, since a layer imports only its own and those below"
	}
	return "the layer the matrix allows"
}

// What it costs when this fails: a package reaches up a layer or across to
// another adapter, and the moves that take such imports out
// are undone one import at a time, unseen.
func TestEveryImportRunsWithTheLayersOrIsInTheBaseline(t *testing.T) {
	module, imports := goImports(t)
	if _, ok := imports[module+"/internal/kernel/spec"]; !ok {
		t.Fatal("go list found no internal/kernel/spec, so the list was not read as this test thinks")
	}
	baseline, baseFaults := readBaseline(readGolangci(t))
	faults, against := layerFaults(module, imports, legacy, baseline)
	for _, f := range slices.Concat(legacyFaults, baseFaults, faults) {
		t.Error(f)
	}
	if len(legacy) == 0 || len(baseline) == 0 {
		t.Fatalf("read %d legacy entries and %d baseline lines, so this checked little", len(legacy), len(baseline))
	}
	if len(against) != len(baseline) && len(faults) == 0 {
		t.Errorf("the baseline has %d lines and %d imports run against the grain: a line is there twice", len(baseline), len(against))
	}
}

// The check above, against a planted module: an import up a layer, one
// across two adapters, one within an adapter, a held line and a stale one,
// a package in no layer, one in two, and a legacy entry with no package.
func TestTheLayerTestFindsWhatRunsAgainstTheGrain(t *testing.T) {
	const m = "example.com/skein"
	leg := map[string]place{
		"internal/state":   {domain, ""},
		"internal/plan":    {app, ""},
		"internal/kernel2": {kernel, ""},
		"internal/gone":    {facts, ""},
		"internal/facts/x": {facts, ""},
	}
	got, against := layerFaults(m, map[string][]string{
		m + "/internal/kernel/spec":                  {"strings"},
		m + "/internal/state":                        {m + "/internal/kernel/spec", m + "/internal/plan"},
		m + "/internal/plan":                         {m + "/internal/state", m + "/internal/adapters/proc"},
		m + "/internal/adapters/runtime/claude":      {m + "/internal/adapters/runtime/claude/read", m + "/internal/adapters/launcher/tmux"},
		m + "/internal/adapters/runtime/claude/read": nil,
		m + "/internal/adapters/launcher/tmux":       nil,
		m + "/internal/adapters/proc":                nil,
		m + "/internal/surfaces/cli":                 {m + "/internal/plan", m + "/internal/tooling/clitest", m + "/internal/facts/x"},
		m + "/internal/tooling/clitest":              {m + "/internal/surfaces/cli"},
		m + "/internal/facts/x":                      nil,
		m + "/internal/kernel2":                      nil,
		m + "/internal/stray":                        nil,
		m + "/cmd/skein":                             {m + "/internal/adapters/proc", m + "/internal/surfaces/cli"},
	}, leg, []string{"state -> plan", "plan -> state"})
	want := []string{
		".golangci.yml's layer baseline holds plan -> state, which no import makes now: delete its exclusion, the baseline only shrinks",
		"internal/adapters/runtime/claude (L1 adapters) imports internal/adapters/launcher/tmux (L1 adapters), against the layers' access rules: take what it needs through a type in kernel/spec, since an adapter stands alone",
		"internal/facts/x is in a layer's directory and in legacy: delete testdata/legacy/facts-x.txt",
		"internal/plan (L4 application) imports internal/adapters/proc (L1 adapters), against the layers' access rules: take what it needs through an interface in kernel/spec that cmd/skein registers",
		"internal/stray is in no layer: put it under internal/<layer>/, since the structure enforces the layers",
		"internal/surfaces/cli (L5 surfaces) imports internal/facts/x (L2 facts), against the layers' access rules: take what it needs through an application package",
		"internal/surfaces/cli (L5 surfaces) imports internal/tooling/clitest (tooling), against the layers' access rules: take what it needs through a test file: tooling is for tests",
		"testdata/legacy/gone.txt places internal/gone, which is no package now: delete the file",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	wantAgainst := []string{"adapters/runtime/claude -> adapters/launcher/tmux", "plan -> adapters/proc", "state -> plan",
		"surfaces/cli -> facts/x", "surfaces/cli -> tooling/clitest"}
	if !slices.Equal(against, wantAgainst) {
		t.Errorf("against the grain: %v, want %v", against, wantAgainst)
	}
}

// The schema/ folder is folded into the one module without crossing a
// boundary. A planted import of internal/ in schema/ reds, and so does the
// kernel reaching for the schema; the schema's own packages, and a layer
// above the kernel importing it, pass.
//
// What it costs when this fails: the one public schema pulls skein's
// packages into every reader of it, unseen, since go.mod no longer keeps
// it apart.
func TestTheSchemaImportsNothingOfSkeins(t *testing.T) {
	const m = "example.com/skein"
	got, against := layerFaults(m, map[string][]string{
		m + "/schema":                {},
		m + "/schema/record":         {"strings", m + "/internal/kernel/spec"},
		m + "/schema/ddl":            {m + "/schema/record", m + "/internal/facts/ledger"},
		m + "/internal/kernel/spec":  {m + "/schema/record"},
		m + "/internal/facts/ledger": {m + "/schema/record", m + "/schema/ddl"},
		m + "/internal/domain/cost":  {m + "/schema/record"},
		m + "/internal/adapters/pg":  {m + "/schema/ddl"},
		m + "/cmd/skein":             {m + "/schema/record"},
	}, nil, nil)
	want := []string{
		"internal/kernel/spec (L0 kernel) imports schema/record (the record schema), against the layers' access rules: take what it needs through a value handed down, since the kernel imports nothing of skein's outside it",
		"schema/ddl (the record schema) imports internal/facts/ledger (L2 facts), against the layers' access rules: take what it needs through the standard library, since the schema imports nothing of skein's outside schema/",
		"schema/record (the record schema) imports internal/kernel/spec (L0 kernel), against the layers' access rules: take what it needs through the standard library, since the schema imports nothing of skein's outside schema/",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if wantAgainst := []string{"kernel/spec -> schema/record", "schema/ddl -> facts/ledger", "schema/record -> kernel/spec"}; !slices.Equal(against, wantAgainst) {
		t.Errorf("against the grain: %v, want %v", against, wantAgainst)
	}
}

// Each legacy shard is one line in its own file. A file with no line
// or two, a line in another's file and a line that is not "path layer
// [adapter]" are each refused, naming the file; what is right reads as it
// did.
//
// What it costs when this fails: a shard emptied by a move stays behind, or
// two moves' lines share a file again and collide.
func TestALayerShardHoldsOneLineInItsOwnFile(t *testing.T) {
	dir := t.TempDir()
	put := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("legacy/runtime-claude-transcript.txt", "internal/runtime/claude/transcript adapters runtime/claude\n")
	put("legacy/index.txt", "internal/index facts\n")
	put("legacy/plan.txt", "")
	put("legacy/jobs.txt", "internal/jobs app jobs\n")
	put("legacy/talk.txt", "internal/talk application\n")
	put("legacy/watch.txt", "internal/report app\n")
	got, faults := readLegacy(filepath.Join(dir, "legacy"))
	if len(got) != 2 || got["internal/runtime/claude/transcript"] != (place{adapters, "runtime/claude"}) || got["internal/index"] != (place{facts, ""}) {
		t.Errorf("read %v", got)
	}
	for _, want := range []string{
		"legacy/plan.txt holds no line",
		`legacy/jobs.txt: "internal/jobs app jobs" is not`,
		`legacy/talk.txt: "internal/talk application" is not`,
		"legacy/watch.txt holds internal/report, whose file is report.txt",
	} {
		if !slices.ContainsFunc(faults, func(f string) bool { return strings.Contains(f, want) }) {
			t.Errorf("no fault says %q:\n%s", want, strings.Join(faults, "\n"))
		}
	}
	if len(faults) != 4 {
		t.Errorf("%d legacy faults, want 4:\n%s", len(faults), strings.Join(faults, "\n"))
	}
}

// kernelMax is how many lines of code a kernel package holds before it is
// a review: the kernel is types and their constructors.
const kernelMax = 200

// oversize are the kernel packages reviewed past kernelMax, each with why.
var oversize = map[string]string{
	// The index's facts landed here before the layers: types but for Facts.Cut
	// and Identify, which a later move takes to the index's layer
	"internal/kernel/fact": "the index's fact types, until the index's facts move to their own package",
	// spec.Account, 17 lines of one plain value, came to a package that
	// stood at 200: types only, and the slots still to come. The ports'
	// values, Block, Observation and Event, came after.
	"internal/kernel/spec": "plain values the layers share, past 200 with the Account type, the ports' values and the launcher slot",
	// The ports' contract suites: a table of promises per slot, which grows
	// by one suite per port.
	"internal/kernel/spec/contract": "the ports' contract suites, one per slot of kernel/spec, past 200 with the five smaller slots' and the launcher's",
}

// kernelFaults is each kernel package in lines, path below the module to
// its lines of non-test code, past kernelMax and not in allowed, and each
// entry of allowed no package is past it any more.
func kernelFaults(lines map[string]int, allowed map[string]string) []string {
	var out []string
	for pkg, n := range lines {
		if _, ok := allowed[pkg]; n > kernelMax && !ok {
			out = append(out, fmt.Sprintf("%s is %d lines of code, past the kernel's %d: split it, or move what is not a type to the layer that uses it", pkg, n, kernelMax))
		}
	}
	for pkg := range allowed {
		if lines[pkg] <= kernelMax {
			out = append(out, fmt.Sprintf("oversize allows %s, which is not past %d lines now: take it out", pkg, kernelMax))
		}
	}
	slices.Sort(out)
	return out
}

// kernelLines is each package under internal/kernel, by path below the
// module, and its lines of non-test Go.
func kernelLines(t *testing.T) map[string]int {
	t.Helper()
	tree := repoTree(t)
	lines := map[string]int{}
	for _, p := range filesIn(t, func(rel string) bool {
		return strings.HasPrefix(rel, "internal/kernel/") && strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "testdata")
	}) {
		lines[path.Dir(p)] += strings.Count(string(tree[p].Data), "\n")
	}
	return lines
}

// What it costs when this fails: the kernel, which every layer imports,
// grows logic of its own, and a change to it reaches every package.
func TestTheKernelHoldsTypesNotLogic(t *testing.T) {
	lines := kernelLines(t)
	if lines["internal/kernel/spec"] == 0 {
		t.Fatal("no internal/kernel/spec found, so this checked nothing")
	}
	for _, f := range kernelFaults(lines, oversize) {
		t.Error(f)
	}
}

// The size rule, against planted packages: one past it, one allowed past
// it, and an allowance no package needs.
func TestTheKernelSizeRuleFindsAGrownPackage(t *testing.T) {
	got := kernelFaults(map[string]int{"internal/kernel/spec": 120, "internal/kernel/big": 201, "internal/kernel/fact": 267, "internal/kernel/small": 90},
		map[string]string{"internal/kernel/fact": "reviewed", "internal/kernel/small": "once big"})
	want := []string{
		"internal/kernel/big is 201 lines of code, past the kernel's 200: split it, or move what is not a type to the layer that uses it",
		"oversize allows internal/kernel/small, which is not past 200 lines now: take it out",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
