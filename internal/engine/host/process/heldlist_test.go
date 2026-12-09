package process

// The Engine's list as a test keeps it, in memory, where the process keeps
// its own in the machine database.

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// heldList is a list held in memory, refusing a roster by a relative path
// as the machine database does.
type heldList struct {
	mu   sync.Mutex
	have []spec.Fleet
}

func (h *heldList) Read(context.Context) ([]spec.Fleet, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.have), nil
}

func (h *heldList) Hand(_ context.Context, f spec.Fleet) (bool, error) {
	if !filepath.IsAbs(f.File) {
		return false, errors.New(f.Name + "'s roster is not a full path")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := slices.IndexFunc(h.have, func(g spec.Fleet) bool { return g.Name == f.Name }); i >= 0 {
		same := h.have[i].Same(f)
		h.have[i] = f
		return !same, nil
	}
	h.have = append(h.have, f)
	slices.SortFunc(h.have, func(a, b spec.Fleet) int { return strings.Compare(a.Name, b.Name) })
	return true, nil
}

func (h *heldList) Take(_ context.Context, name string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.have)
	h.have = slices.DeleteFunc(h.have, func(g spec.Fleet) bool { return g.Name == name })
	return len(h.have) != n, nil
}
