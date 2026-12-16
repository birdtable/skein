package main

import (
	"bytes"
	"strings"
	"testing"
)

// A branch push's os-files member lists the module for four systems, which takes 20 s at load 12, and
// what it checks, which Go file is built on some systems and not others, moves only when a Go file
// comes or goes, a build constraint or the cgo import changes, or the exemption rows or the module
// graph do. osreach says whether a push's diff is one of those.
//
// What it costs when this fails: a push that adds a system's file with no row is not refused until the
// drain, or every push of edited Go bodies pays the member's 20 s.
func TestOsreachSaysYesOnlyWhenAPushCanMoveAFileBetweenSystems(t *testing.T) {
	t.Parallel()
	const edit = "diff --git a/p/a.go b/p/a.go\n--- a/p/a.go\n+++ b/p/a.go\n@@ -3 +3 @@\n-	x := 1\n+	x := 2\n"
	for _, tc := range []struct {
		name, diff string
		want       bool
	}{
		{"an edited body", edit, false},
		{"nothing", "", false},
		{"a file added", edit + "diff --git a/p/b_windows.go b/p/b_windows.go\nnew file mode 100644\n--- /dev/null\n+++ b/p/b_windows.go\n@@ -0,0 +1 @@\n+package p\n", true},
		{"a file deleted", edit + "diff --git a/p/c.go b/p/c.go\ndeleted file mode 100644\n--- a/p/c.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-package p\n", true},
		{"a constraint added", edit + "@@ -1 +1,2 @@\n+//go:build linux\n", true},
		{"a constraint dropped", "--- a/p/a.go\n+++ b/p/a.go\n@@ -1,2 +1 @@\n-// +build linux\n", true},
		{"the cgo import", "--- a/p/a.go\n+++ b/p/a.go\n@@ -4 +4 @@\n+import \"C\"\n", true},
		{"the exemption rows", "diff --git a/gate/exemptions.yaml b/gate/exemptions.yaml\n--- a/gate/exemptions.yaml\n+++ b/gate/exemptions.yaml\n@@ -1 +1 @@\n-a\n+b\n", true},
		{"the module graph", "diff --git a/go.mod b/go.mod\n--- a/go.mod\n+++ b/go.mod\n@@ -1 +1 @@\n-a\n+b\n", true},
		{"a comment that names a constraint", "--- a/p/a.go\n+++ b/p/a.go\n@@ -4 +4 @@\n+// the //go:build line is above\n", false},
	} {
		var out bytes.Buffer
		if code := osreach(strings.NewReader(tc.diff), &lines{w: &out}); code != 0 {
			t.Fatalf("%s: exit %d", tc.name, code)
		}
		if got := strings.TrimSpace(out.String()) == "yes"; got != tc.want {
			t.Errorf("%s: osreach said %v, want %v", tc.name, got, tc.want)
		}
	}
}

// task os-files runs the member only on what osreach says yes to.
func TestTaskOsFilesRunsOnlyWhereTheDiffCanMoveABuild(t *testing.T) {
	t.Parallel()
	block := taskBlock(read(t, "Taskfile.yml"), "os-files")
	for _, want := range []string{"{{.GATE}} osreach", "git diff -U0 --no-renames {{.BASE}}...HEAD", "go.mod go.sum"} {
		if !strings.Contains(block, want) {
			t.Errorf("task os-files has no %q:\n%s", want, block)
		}
	}
}
