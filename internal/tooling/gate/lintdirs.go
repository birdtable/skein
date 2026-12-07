package main

import (
	"context"
	"os/exec"
	"strings"
)

// lintdirsFormat is go list's line for a package: its path, its module's and whether lint keeps it. A folder is
// dropped only when go finds no file in it for the system and the cgo setting it is run under and
// does find files its build constraints left out ("build constraints exclude all Go files"), as
// with a folder whose every file is //go:build cgo, listed with cgo off. A folder with a file, a
// test, or with nothing to say why it holds none (a folder that is not there, a real error) is
// kept, so go vet and golangci-lint report it themselves.
const lintdirsFormat = `{{.ImportPath}} {{with .Module}}{{.Path}}{{else}}-{{end}} {{if or .GoFiles .CgoFiles .TestGoFiles .XTestGoFiles}}keep{{else if .IgnoredGoFiles}}drop{{else}}keep{{end}}`

// lintdirs prints the patterns of args that hold Go files for the GOOS and CGO_ENABLED the go
// tool is run under, one per line as ./folder below the module (golangci-lint takes folders, not
// import paths), in the order go lists them. A pattern with ... is listed as
// go reads it, so ./... names only the packages that build. Nothing printed means nothing to lint
// for this system, which task lint says and does not run on (go vet with no argument vets the
// folder it stands in).
func lintdirs(list func(args ...string) ([]byte, error), args []string, o, e *lines) int {
	out, err := list(append([]string{"list", "-e", "-f", lintdirsFormat}, args...)...)
	if err != nil {
		e.f("gate lintdirs: go list: %v\n%s", err, out)
		return 1
	}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "keep" {
			continue
		}
		path := f[0]
		if rest, ok := strings.CutPrefix(path, f[1]+"/"); ok {
			path = "./" + rest
		} else if path == f[1] {
			path = "."
		}
		o.f("%s\n", path)
	}
	return 0
}

// goList runs the Go tool, as flakes.go and gotier.go do (gate/runs.txt), with the gate's own
// environment, which lint's two runs set GOOS in.
func goList(args ...string) ([]byte, error) {
	return exec.CommandContext(context.Background(), "go", args...).Output() //nolint:gosec,forbidigo // the Go tool, as clitest starts it (gate/runs.txt), with the patterns the push changed
}
