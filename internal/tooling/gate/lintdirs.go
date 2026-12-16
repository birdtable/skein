package main

import (
	"context"
	"fmt"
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
	return lintdirsOnly(list, args, nil, o, e)
}

// lintdirsOnly is lintdirs keeping, when only is set, the packages whose import path it holds.
func lintdirsOnly(list func(args ...string) ([]byte, error), args []string, only map[string]bool, o, e *lines) int {
	out, err := list(append([]string{"list", "-e", "-f", lintdirsFormat}, args...)...)
	if err != nil {
		e.f("gate lintdirs: go list: %v\n%s", err, out)
		return 1
	}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "keep" || (only != nil && !only[f[0]]) {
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

// filesFormat is go list's line for a package: its path and every Go file it builds, tests included,
// for the system it is listed under.
const filesFormat = `{{.ImportPath}} {{join .GoFiles ","}} {{join .CgoFiles ","}} {{join .TestGoFiles ","}} {{join .XTestGoFiles ","}}`

// lintdirsUnlike is lintdirs for the system the go tool runs under, left to the packages that
// build other files there than under other (GOOS=darwin, unlike linux): a package whose files are
// the same on both reads the same to a linter, so the second run adds nothing to the first's
// findings. list takes the system to list under, empty for the gate's own.
func lintdirsUnlike(list func(goos string, args ...string) ([]byte, error), other string, args []string, o, e *lines) int {
	files := func(goos string) (map[string]string, error) {
		out, err := list(goos, append([]string{"list", "-e", "-f", filesFormat}, args...)...)
		if err != nil {
			return nil, fmt.Errorf("%w\n%s", err, out)
		}
		m := map[string]string{}
		for line := range strings.Lines(string(out)) {
			path, rest, _ := strings.Cut(strings.TrimRight(line, "\n"), " ")
			m[path] = rest
		}
		return m, nil
	}
	here, err := files("")
	if err != nil {
		e.f("gate lintdirs: go list: %v\n", err)
		return 1
	}
	there, err := files(other)
	if err != nil {
		e.f("gate lintdirs: go list: %v\n", err)
		return 1
	}
	unlike := map[string]bool{}
	for path, f := range here {
		if g, ok := there[path]; !ok || g != f {
			unlike[path] = true
		}
	}
	return lintdirsOnly(func(a ...string) ([]byte, error) { return list("", a...) }, args, unlike, o, e)
}

// goListUnder is goList under the system goos names, the gate's own when it is empty.
func goListUnder(goos string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(context.Background(), "go", args...) //nolint:gosec,forbidigo // the Go tool, as goList starts it (gate/runs.txt)
	if goos != "" {
		cmd.Env = append(cmd.Environ(), "GOOS="+goos)
	}
	return cmd.Output()
}
