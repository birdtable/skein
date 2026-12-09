package repo

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A-31, A-32: go-proc reads the process and machine ports on every system,
// Windows too, so in go list -deps of the binary for Linux, macOS and Windows
// no package of this module imports gopsutil, and the macOS build links none
// at all (its purego takes over the runtime's cgo hooks). go-proc's load is
// built on gopsutil's load.Avg, so the other builds link what go-proc
// imports, and no more. Each build's listing must name the module's own
// packages, so the test is seen to read the build it names.
//
// What it costs when this fails: gopsutil's process, memory and host readers
// are linked into skein's builds again, beside go-proc's, which A-31 and A-32
// took out.
func TestNoPackageImportsGopsutil(t *testing.T) {
	t.Parallel()
	module, _ := goImports(t)
	root := filepath.Join("..", "..", "..")
	for _, goos := range []string{"linux", "darwin", "windows"} {
		for _, goarch := range []string{"amd64", "arm64"} {
			out, err := goCommandEnv(root, []string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0"},
				"list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./cmd/skein")
			if err != nil {
				t.Fatalf("%s/%s: %v", goos, goarch, err)
			}
			if !strings.Contains(string(out), module+"/cmd/skein ") {
				t.Fatalf("%s/%s: go list names no package of %s, so this reads no build", goos, goarch, module)
			}
			ours, linked := gopsutilUse(string(out), module)
			switch {
			case len(ours) > 0:
				t.Errorf("%s/%s: %s import gopsutil: go-proc reads every system (A-32)", goos, goarch, strings.Join(ours, ", "))
			case goos == "darwin" && len(linked) > 0:
				t.Errorf("%s/%s links %s: the macOS build links no gopsutil (A-31)", goos, goarch, strings.Join(linked, ", "))
			}
		}
	}
}

// gopsutilUse reads go list's lines, a package then its imports: the
// packages of module that import gopsutil, and every gopsutil package linked.
func gopsutilUse(out, module string) (ours, linked []string) {
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if isGopsutil(f[0]) {
			linked = append(linked, f[0])
		}
		if strings.HasPrefix(f[0], module+"/") && slices.ContainsFunc(f[1:], isGopsutil) {
			ours = append(ours, f[0])
		}
	}
	return ours, linked
}

func isGopsutil(p string) bool { return strings.HasPrefix(p, "github.com/shirou/gopsutil") }
