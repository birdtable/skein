package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// osfilesFormat is go list's line for a package: its folder, then the Go files its build left
// out. A file is left out for a system's name or build line, for a tag (race), or for cgo, and go
// list does not say which.
const osfilesFormat = `{{.Dir}}|{{range .IgnoredGoFiles}}{{.}} {{end}}`

// osfiles is 1 when a Go file is built for some of systems and left out of the build for
// others, and gate/exemptions.yaml holds no row for its path: the file names a system, in its
// file name or on a //go:build line (arch.ports.24). A file left out on every system, for cgo or
// a tag, is not one: only the file that differs by system is. A static check of the tree: go list,
// no compile, no test, with cgo off so a cgo file is left out everywhere and the host does not
// differ from the rest.
//
// The os-code test over every tracked file stays the drain's scan; this is what a branch push
// can afford (#4681).
func osfiles(root string, list func(goos string) ([]byte, error), exemptions string, systems []string, o, e *lines) int {
	rows, err := exemptedPaths(exemptions)
	if err != nil {
		e.f("gate osfiles: %v\n", err)
		return 1
	}
	type listed struct {
		out []byte
		err error
	}
	got := make([]listed, len(systems))
	var wg sync.WaitGroup
	for i, goos := range systems {
		wg.Go(func() { got[i].out, got[i].err = list(goos) })
	}
	wg.Wait()
	left := map[string][]string{}
	for i, goos := range systems {
		if got[i].err != nil {
			e.f("gate osfiles: go list for %s: %v\n%s", goos, got[i].err, got[i].out)
			return 1
		}
		for line := range strings.Lines(string(got[i].out)) {
			dir, files, _ := strings.Cut(strings.TrimSpace(line), "|")
			for f := range strings.FieldsSeq(files) {
				p := filepath.ToSlash(filepath.Join(dir, f))
				left[p] = append(left[p], goos)
			}
		}
	}
	var bad []string
	for p, on := range left {
		if len(on) == len(systems) {
			continue
		}
		if rel := relTo(root, p); !slices.Contains(rows, rel) {
			bad = append(bad, rel+": left out on "+strings.Join(on, ", ")+" and built on the rest")
		}
	}
	slices.Sort(bad)
	for _, b := range bad {
		o.f("osfiles: %s; add a row to %s, or move what names the system to its platform library\n", b, exemptions)
	}
	if len(bad) > 0 {
		return 1
	}
	o.f("osfiles: every Go file that differs by system among %s has its row in %s\n", strings.Join(systems, ", "), exemptions)
	return 0
}

// pathRow is a row of gate/exemptions.yaml's path line.
var pathRow = regexp.MustCompile(`(?m)^\s+path:\s*(\S+)\s*$`)

// exemptedPaths are the paths the rows of file name.
func exemptedPaths(name string) ([]string, error) {
	b, err := os.ReadFile(name) //nolint:gosec // the exemptions file the gate names, as every gate helper reads its files
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range pathRow.FindAllStringSubmatch(string(b), -1) {
		out = append(out, m[1])
	}
	return out, nil
}

// relTo is p below root, the module's folder.
func relTo(root, p string) string {
	if rel, err := filepath.Rel(filepath.ToSlash(root), p); err == nil {
		return filepath.ToSlash(rel)
	}
	return p
}

// goListFor runs go list over the module for one system, cgo off, as lintdirs' goList does
// (gate/runs.txt): the environment the gate was run in, with the system set.
func goListFor(goos string) ([]byte, error) {
	cmd := exec.CommandContext(context.Background(), "go", "list", "-e", "-f", osfilesFormat, "./...") //nolint:forbidigo // the Go tool, as lintdirs starts it (gate/runs.txt)
	cmd.Env = append(cmd.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
	return cmd.Output()
}
