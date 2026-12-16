package main

import (
	"bufio"
	"io"
	"strings"
)

// osreachPaths are the files whose change alone can move a Go file between systems' builds besides the Go
// files themselves: the exemption rows and the module graph.
func osreachPaths() []string { return []string{"gate/exemptions.yaml", "go.mod", "go.sum"} }

// osreach reads git diff -U0's output over the Go files and osreachPaths from in and prints "yes" when the
// push can change which systems build a Go file: a Go file added, deleted or renamed, a line that
// is, or was, a build constraint or the cgo import, or a changed path of osreachPaths. It prints
// nothing for a push of edited Go bodies alone, whose file lists are the ones go list read before.
func osreach(in io.Reader, o *lines) int {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		if osreachLine(sc.Text()) {
			o.f("yes\n")
			return 0
		}
	}
	return 0
}

// osreachLine is whether one line of the diff says the build moved.
func osreachLine(line string) bool {
	switch {
	case strings.HasPrefix(line, "--- /dev/null"), strings.HasPrefix(line, "+++ /dev/null"):
		return true
	case strings.HasPrefix(line, "diff --git "):
		for _, p := range osreachPaths() {
			if strings.HasSuffix(line, " b/"+p) {
				return true
			}
		}
		return false
	case strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
		return false
	case strings.HasPrefix(line, "+"), strings.HasPrefix(line, "-"):
		body := strings.TrimSpace(line[1:])
		return strings.HasPrefix(body, "//go:build") || strings.HasPrefix(body, "// +build") || body == `import "C"`
	}
	return false
}
