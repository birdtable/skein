package prune

// The build caches every fleet on the machine shares (#3481): skein measures
// them and never cleans them (the operator, 30 Nov).

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/birdtable/skein/internal/facts/agentdir"
)

// shared is said after every shared cache.
const shared = "shared by every fleet, never cleaned by skein: leave it while a fleet runs"

// DoctorDisk is doctor's disk lines: disk, what Said says of project, its
// first line alone where there is no project, then each shared cache. A
// cache's folder is its variable's in getenv, else its usual place under
// home or the folder cacheDir answers, the user's cache folder; what `go
// env -w` set is not read.
func DoctorDisk(disk []string, project string, getenv func(string) string, home string, cacheDir func() (string, error)) []string {
	if project == "" {
		disk = disk[:min(len(disk), 1)]
	}
	userCache, err := cacheDir()
	if err != nil {
		userCache = "" // each cache under it says it is not read
	}
	under := func(base string, parts ...string) string {
		if base == "" {
			return ""
		}
		return filepath.Join(append([]string{base}, parts...)...)
	}
	gopath := under(home, "go")
	if list := filepath.SplitList(getenv("GOPATH")); len(list) > 0 {
		gopath = list[0]
	}
	for _, c := range []struct{ name, variable, usual string }{
		{"GOCACHE", "GOCACHE", under(userCache, "go-build")},
		{"Go module cache", "GOMODCACHE", under(gopath, "pkg", "mod")},
		{"golangci-lint cache", "GOLANGCI_LINT_CACHE", under(userCache, "golangci-lint")},
		{"Playwright browsers", "PLAYWRIGHT_BROWSERS_PATH", under(userCache, "ms-playwright")},
	} {
		dir := c.usual
		if set := getenv(c.variable); set != "" {
			dir = set
		}
		disk = append(disk, c.name+": "+cacheSize(dir, diskEntries))
	}
	return disk
}

// cacheSize is what dir holds, walking at most maxEntries; a folder not
// read says so, never 0 (R5).
func cacheSize(dir string, maxEntries int) string {
	if !filepath.IsAbs(dir) {
		return "not read: no folder is known for it"
	}
	s, err := agentdir.Size(dir, maxEntries)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "none at " + dir
	case err != nil:
		return "not read: " + err.Error()
	}
	return sized(s.Bytes, s.AtLeast) + " at " + dir + ", " + shared
}
