package machine

import (
	"go/build"
	"strings"
	"testing"
)

const goProc = "github.com/birdtable/go-proc/"

// depsOf is every package outside the standard library that the reader
// pulls in for goos with cgo on, so a package that needs cgo is seen as
// one (CgoFiles) and is not hidden by a build that skips it.
func depsOf(t *testing.T, goos string) map[string]*build.Package {
	t.Helper()
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = goos, "arm64", true
	got := map[string]*build.Package{}
	var walk func(path, dir string)
	walk = func(path, dir string) {
		if _, seen := got[path]; seen || path == "C" || path == "unsafe" {
			return
		}
		p, err := ctx.Import(path, dir, 0)
		if err != nil {
			t.Fatalf("%s for %s: %v", path, goos, err)
		}
		if !strings.Contains(strings.SplitN(path, "/", 2)[0], ".") {
			return // the standard library
		}
		got[path] = p
		for _, imp := range p.Imports {
			walk(imp, p.Dir)
		}
	}
	walk("github.com/birdtable/skein/internal/machine", ".")
	return got
}

// The reader's memory, cores and boot come from go-proc's memory and load,
// and no package it pulls in needs cgo, so the static build (CGO_ENABLED=0)
// of every release archive still reads the machine (#763). The darwin build
// holds no purego and no gopsutil: gopsutil's macOS build links purego,
// which takes over the runtime's cgo hooks when cgo is off (A-31, #3543).
func TestTheReaderBuildsWithCgoOffOnGoProcAndNoPurego(t *testing.T) {
	t.Parallel()
	deps := depsOf(t, "darwin")
	for _, want := range []string{goProc + "memory", goProc + "load"} {
		if deps[want] == nil {
			t.Errorf("the darwin reader does not use %s", want)
		}
	}
	for path, p := range deps {
		if len(p.CgoFiles) > 0 {
			t.Errorf("%s needs cgo (%v): the release builds with CGO_ENABLED=0", path, p.CgoFiles)
		}
		if strings.Contains(path, "/purego") || strings.Contains(path, "/gopsutil/") {
			t.Errorf("the darwin reader pulls in %s", path)
		}
	}
	for path, p := range depsOf(t, "linux") {
		if len(p.CgoFiles) > 0 {
			t.Errorf("%s needs cgo on linux (%v)", path, p.CgoFiles)
		}
	}
}
