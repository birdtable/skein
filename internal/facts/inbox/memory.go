package inbox

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Memory is a Store held in this process, the fake behind the seam: each
// agent's notes by state folder, project and agent, a note's mark its
// place in the agent's count, which never comes round again. Like Rows, it
// writes the agent's wake file as a note is held or the hook nudged, so a
// test that watches the file sees it move.
type Memory struct {
	mu    sync.Mutex
	boxes map[[3]string]*memBox
}

// A memBox is one agent's notes, each with its mark, the last mark given,
// and the handed mark.
type memBox struct {
	notes        []memNote
	last, handed int
}

type memNote struct {
	Note
	mark int
}

var _ Store = (*Memory)(nil)

// NewMemory is a Memory with no note held.
func NewMemory() *Memory { return &Memory{boxes: map[[3]string]*memBox{}} }

// box is the agent's notes, made where there are none. m.mu is held.
func (m *Memory) box(d paths.Dirs, project, agent string) *memBox {
	k := [3]string{d.State, project, agent}
	b := m.boxes[k]
	if b == nil {
		b = &memBox{}
		m.boxes[k] = b
	}
	return b
}

// Watched is Store's: the agent's wake file.
func (*Memory) Watched(d paths.Dirs, project, agent string) (string, error) {
	return wakePath(d, project, agent)
}

// Post is Store's: n held at the agent's next mark, unless a note of its id
// is held, then the wake file written.
func (m *Memory) Post(ctx context.Context, d paths.Dirs, project, agent string, n Note) error {
	if _, err := folder(d, project, agent); err != nil {
		return err
	}
	m.mu.Lock()
	b := m.box(d, project, agent)
	if !slices.ContainsFunc(b.notes, func(h memNote) bool { return h.ID == n.ID }) {
		b.last++
		b.notes = append(b.notes, memNote{Note: n, mark: b.last})
	}
	m.mu.Unlock()
	return wake(ctx, d, project, agent)
}

// Held is Store's.
func (m *Memory) Held(d paths.Dirs, project, agent string, past int) ([]Note, int, error) {
	if _, err := folder(d, project, agent); err != nil {
		return nil, 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.box(d, project, agent)
	var out []Note
	mark := past
	for _, h := range b.notes {
		if h.mark <= past {
			continue
		}
		mark = h.mark
		n := h.Note
		n.Redelivered = h.mark <= b.handed
		out = append(out, n)
	}
	return out, mark, nil
}

var _ Lister = (*Memory)(nil)

// HeldAll is Lister's: every agent's held notes of project under d.
func (m *Memory) HeldAll(d paths.Dirs, project string) (map[string][]Marked, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]Marked{}
	for k, b := range m.boxes {
		if k[0] != d.State || k[1] != project {
			continue
		}
		for _, h := range b.notes {
			n := h.Note
			n.Redelivered = h.mark <= b.handed
			out[k[2]] = append(out[k[2]], Marked{Note: n, Mark: h.mark})
		}
	}
	return out, nil
}

// Handed is Store's.
func (m *Memory) Handed(d paths.Dirs, project, agent string, mark int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.box(d, project, agent)
	b.handed = max(b.handed, mark)
	return nil
}

// TakeTo is Store's.
func (m *Memory) TakeTo(_ context.Context, d paths.Dirs, project, agent string, mark int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.box(d, project, agent)
	b.notes = slices.DeleteFunc(b.notes, func(h memNote) bool { return h.mark <= mark })
	return nil
}

// Drop is Store's.
func (m *Memory) Drop(_ context.Context, d paths.Dirs, project, agent string, out spec.LetGo) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.box(d, project, agent)
	b.notes = slices.DeleteFunc(b.notes, func(h memNote) bool { return slices.Contains(out.IDs, h.ID) })
	return nil
}

// Nudge is Store's: the wake file written.
func (*Memory) Nudge(ctx context.Context, d paths.Dirs, project, agent string) error {
	return wake(ctx, d, project, agent)
}

// Kick is Store's: the wake file written.
func (*Memory) Kick(ctx context.Context, d paths.Dirs, project, agent string, _ time.Time) error {
	return wake(ctx, d, project, agent)
}
