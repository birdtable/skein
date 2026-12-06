package repo

// The kernel (L0) is values and slots, and imports the standard
// library and itself. The standard library includes net and net/http, so a
// kernel package that dials out would pass the layers test; this holds it.
// os/exec is held to its owners and database/sql to the index the same way
// (oneinterface_test.go, onestore_test.go).

import (
	"slices"
	"strings"
	"testing"
)

// kernelNetAllowed are the network imports a kernel package may make, each as
// "<package path relative to the module> <import>". It starts empty and only
// shrinks: a kernel package that needs the network belongs in a higher layer.
// Two stand today, both parsers that dial nothing: redact reads URLs and
// addresses to hide the secrets in them.
var kernelNetAllowed = []string{
	"internal/kernel/redact net/netip",
	"internal/kernel/redact net/url",
}

// isNetwork reports whether an import is net or a package under net/.
func isNetwork(path string) bool {
	return path == "net" || strings.HasPrefix(path, "net/")
}

// kernelNet is every package under internal/kernel in imports that imports a
// network package the allow list does not name, as "<package> imports <path>".
func kernelNet(module string, imports map[string][]string, allowed []string) []string {
	var out []string
	for pkg, deps := range imports {
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		if rel != "internal/kernel" && !strings.HasPrefix(rel, "internal/kernel/") {
			continue
		}
		for _, d := range deps {
			if isNetwork(d) && !slices.Contains(allowed, rel+" "+d) {
				out = append(out, pkg+" imports "+d)
			}
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a kernel package dials out, and every layer
// above it, and every test that builds it, depends on a network the kernel
// was never meant to know of.
func TestTheKernelImportsNoNetworkPackage(t *testing.T) {
	module, imports := goImports(t)
	if module == "" || len(imports[module+"/internal/kernel/spec"]) == 0 {
		t.Fatal("go list found no internal/kernel/spec with imports, so this checked nothing")
	}
	for _, v := range kernelNet(module, imports, kernelNetAllowed) {
		t.Errorf("%s, and the kernel imports no network package", v)
	}
}

// The check above, against planted packages: net and anything under it is
// found in the kernel, the allow list excuses only what it names, and a
// package outside the kernel, or one named like net, is left alone.
func TestTheKernelNetworkGuardFindsAPlantedImport(t *testing.T) {
	const m = "example.com/skein"
	imports := map[string][]string{
		m + "/internal/kernel/spec":     {"net/http", "time"},
		m + "/internal/kernel/paths":    {"net"},
		m + "/internal/kernel/redact":   {"net/url"},
		m + "/internal/kernel/clock":    {"time", "net/netip"},
		m + "/internal/kernel/seam":     {"sync", "internal/network"},
		m + "/internal/view/read":       {"net/http"},
		m + "/internal/kernelish/other": {"net"},
	}
	got := kernelNet(m, imports, []string{"internal/kernel/redact net/url"})
	want := []string{
		m + "/internal/kernel/clock imports net/netip",
		m + "/internal/kernel/paths imports net",
		m + "/internal/kernel/spec imports net/http",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
}
