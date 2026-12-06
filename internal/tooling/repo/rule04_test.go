package repo

// Hard rule 4: a package imports only what the layers allow.
// layers_test.go holds it over the tree; this row plants an import up a layer.

import (
	"slices"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 4, Name: "imports run with the layers", Holds: rule04Holds, Planted: rule04Planted})
}

// rule04Holds is layerFaults over the real tree and its baseline, .golangci.yml's
// exclusions, with what reading them and legacy's folder found.
func rule04Holds(t *testing.T) []string {
	module, imports := goImports(t)
	baseline, baseFaults := readBaseline(readGolangci(t))
	faults, _ := layerFaults(module, imports, legacy, baseline)
	return slices.Concat(legacyFaults, baseFaults, faults)
}

// rule04Planted is layerFaults over a module in which the kernel imports an
// application package, up two layers, with an empty baseline.
func rule04Planted(*testing.T) []string {
	const m = "example.com/skein"
	faults, _ := layerFaults(m, map[string][]string{
		m + "/internal/kernel/spec": {m + "/internal/app/observe"},
		m + "/internal/app/observe": nil,
	}, nil, nil)
	return faults
}
