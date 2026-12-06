package repo

// #3442: the ledger's Append chains each line under go-files'
// write.AppendAfter, whose hold is the only lock it takes. So
// internal/facts/ledger has no lock code of its own: no file of the package
// imports golang.org/x/sys or syscall, and none carries a build constraint,
// so it builds for every system.

import (
	"fmt"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ledgerLockFaults is each of the ledger package's Go files, tests left
// out, that imports a system call package or carries a build constraint,
// in its name or a //go:build line.
func ledgerLockFaults(files map[string][]byte) []string {
	var out []string
	for p, src := range files {
		if path.Dir(p)+"/" != ledgerPkg || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, src, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			out = append(out, fmt.Sprintf("%s does not parse: %v", p, err))
			continue
		}
		for _, im := range f.Imports {
			if ip, _ := strconv.Unquote(im.Path.Value); ip == "syscall" || ip == "golang.org/x/sys" || strings.HasPrefix(ip, "golang.org/x/sys/") {
				out = append(out, fmt.Sprintf("%s imports %s: the ledger takes its lock through go-files' AppendAfter", p, ip))
			}
		}
		for line := range strings.SplitSeq(string(src), "\n") {
			if constraint.IsGoBuild(line) || constraint.IsPlusBuild(line) {
				out = append(out, fmt.Sprintf("%s carries %q: the ledger builds for every system", p, line))
			}
		}
		if base := strings.TrimSuffix(path.Base(p), ".go"); strings.Contains(base, "_") && systemSuffix(base) {
			out = append(out, fmt.Sprintf("%s is built for one system by its name: the ledger builds for every system", p))
		}
	}
	slices.Sort(out)
	return out
}

// systemSuffix is whether a file's base name ends in a GOOS or GOARCH the
// go tool reads as a build constraint.
func systemSuffix(base string) bool {
	parts := strings.Split(base, "_")
	for _, s := range parts[len(parts)-min(2, len(parts)-1):] {
		switch s {
		case "unix", "linux", "darwin", "windows", "freebsd", "openbsd", "netbsd", "plan9", "js", "wasip1",
			"amd64", "arm64", "386", "arm", "wasm":
			return true
		}
	}
	return false
}

// The ledger package has no lock code of its own: no file imports syscall
// or golang.org/x/sys or carries a build constraint. An x/sys/unix import
// planted in append.go, a //go:build line and a file named for one system
// are each found.
//
// What it costs when this fails: a second lock beside go-files' hold, which
// the Windows and freebsd builds of the ledger do not have.
func TestTheLedgerHasNoLockOfItsOwn(t *testing.T) {
	t.Parallel()
	files := map[string][]byte{}
	for p, f := range repoTree(t) {
		files[p] = f.Data
	}
	if _, ok := files[ledgerPkg+"append.go"]; !ok {
		t.Fatalf("no %sappend.go in the tree", ledgerPkg)
	}
	for _, f := range ledgerLockFaults(files) {
		t.Error(f)
	}

	appendSrc := string(files[ledgerPkg+"append.go"])
	for name, plant := range map[string]map[string][]byte{
		"a system call import": {ledgerPkg + "append.go": []byte(strings.Replace(appendSrc, "import (", "import (\n\t\"golang.org/x/sys/unix\"", 1) +
			"\nfunc pid() int { return unix.Getpid() }\n")},
		"a build line":     {ledgerPkg + "append.go": []byte("//go:build unix\n\n" + appendSrc)},
		"a file by system": {ledgerPkg + "lock_unix.go": []byte("package ledger\n")},
	} {
		planted := maps.Clone(files)
		maps.Copy(planted, plant)
		if len(ledgerLockFaults(planted)) == 0 {
			t.Errorf("%s planted in the ledger was not found", name)
		}
	}
}
