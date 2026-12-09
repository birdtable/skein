package cmd

// The Engine's list as the tests keep it: in memory, one per state folder,
// where the binary reaches the Engine's own through its door.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// memoryLists is each state folder's list, made at its first use.
var memoryLists sync.Map //nolint:gochecknoglobals // the tests' stand-in for the Engine's machine database

// memoryList is the list of the Engine of state, as wire_worker.go hands
// in the door's.
func memoryList(state string) spec.FleetList {
	v, _ := memoryLists.LoadOrStore(state, &heldFleets{})
	return v.(*heldFleets)
}

// heldFleets is a list held in memory, refusing a roster by a relative path
// as the Engine does.
type heldFleets struct {
	mu   sync.Mutex
	have []spec.Fleet
}

func (h *heldFleets) Read(context.Context) ([]spec.Fleet, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.have), nil
}

func (h *heldFleets) Hand(_ context.Context, f spec.Fleet) (bool, error) {
	if !filepath.IsAbs(f.File) {
		return false, fmt.Errorf("%s's roster %s is not a full path", f.Name, f.File)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(h.have, func(g spec.Fleet) bool { return g.Name == f.Name })
	if i >= 0 {
		same := h.have[i].Same(f)
		h.have[i] = f
		return !same, nil
	}
	h.have = append(h.have, f)
	slices.SortFunc(h.have, func(a, b spec.Fleet) int { return strings.Compare(a.Name, b.Name) })
	return true, nil
}

func (h *heldFleets) Take(_ context.Context, name string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.have)
	h.have = slices.DeleteFunc(h.have, func(g spec.Fleet) bool { return g.Name == name })
	return len(h.have) != n, nil
}
