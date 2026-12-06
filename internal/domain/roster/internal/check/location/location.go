// Package location holds an agent's folders clear of the protected ones
// (11.5, its first layer). The skein folder, the hooks and the kind files
// live outside every agent's worktree and scratch, so an agent's worktree,
// its working dir or an add_dirs entry that is one of them, holds one, or
// lies inside one is refused, naming both paths. These keys are the ones a
// roster writes. The caller resolves
// the paths and names the protected folders, so this reads nothing.
package location

import (
	"fmt"
	"path/filepath"
	"strings"
)

// A Place is one folder an agent is given: its key, as the roster writes
// it ("worktree", "dir", "add_dirs"), and its path, resolved.
type Place struct {
	Key, Path string
}

// A Protected is one folder no agent's place may reach: what it is ("the
// skein folder", "the hooks") and its path, resolved.
type Protected struct {
	Name, Path string
}

// A Finding is a place refused for the protected folder it reaches.
type Finding struct {
	Place     Place
	Protected Protected
	// Text is the line check prints.
	Text string
}

// Check is the findings of places against protected, in places' order and
// then protected's: none when every place is clear of every protected
// folder. Paths are compared as paths, folder by folder, so /x/skein-old is
// a sibling of /x/skein and passes.
func Check(places []Place, protected []Protected) []Finding {
	var out []Finding
	for _, pl := range places {
		for _, pr := range protected {
			how := reach(pl.Path, pr.Path)
			if how == "" {
				continue
			}
			out = append(out, Finding{Place: pl, Protected: pr, Text: fmt.Sprintf(
				"%s %s %s %s, %s: an agent's folders stay outside the protected ones (11.5)",
				pl.Key, pl.Path, how, pr.Name, pr.Path)})
		}
	}
	return out
}

// reach says how place reaches protected: "is", "holds" or "lies inside",
// or "" when it does not.
func reach(place, protected string) string {
	a, b := filepath.Clean(place), filepath.Clean(protected)
	switch {
	case a == b:
		return "is"
	case within(b, a):
		return "holds"
	case within(a, b):
		return "lies inside"
	}
	return ""
}

// within is whether path is below dir, folder by folder.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
