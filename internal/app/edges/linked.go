package edges

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// localExecAndFiles is the Direction of an adapter that runs a local
// program and reads local files, as the table of edges words it.
const localExecAndFiles = "local exec and files"

// A Link is one adapter cmd/skein linked, as the table of edges
// lists it: what skein doctor --edges and skein edges print, so an adapter
// that is linked but never called still appears.
type Link struct {
	// Adapter is the adapter's name, such as forge/github.
	Adapter string
	// Direction is which way its calls go and over what, in the table of edges' words:
	// "out, network", "in, local file", "local exec and files".
	Direction string
	// Protocol is what a call speaks: "HTTPS, outbound only", "process".
	Protocol string
	// R9 is how a guard on it fails, open or closed, and where.
	R9 string
}

var (
	linkMu sync.Mutex
	links  = map[string]Link{}
)

// Register adds l to the adapters linked: each adapter's Wrap calls it.
// An adapter registered again with the same Link is kept once; one that
// names no adapter, or names one already linked with another direction,
// protocol or R9, is refused, naming both.
func Register(l Link) error {
	if strings.TrimSpace(l.Adapter) == "" {
		return errors.New("a linked adapter has no name")
	}
	linkMu.Lock()
	defer linkMu.Unlock()
	if had, ok := links[l.Adapter]; ok {
		if had != l {
			return fmt.Errorf("adapter %s is linked twice: as %+v and as %+v", l.Adapter, had, l)
		}
		return nil
	}
	links[l.Adapter] = l
	return nil
}

// Linked is every adapter registered, in name order, each once.
func Linked() []Link {
	linkMu.Lock()
	defer linkMu.Unlock()
	out := make([]Link, 0, len(links))
	for _, l := range links {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Link) int { return strings.Compare(a.Adapter, b.Adapter) })
	return out
}
