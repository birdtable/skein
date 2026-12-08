package ledger

import (
	"bytes"
	"context"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Memory is the Book's fake: a chain held in memory, one a state folder,
// sealed as skein-engine's one writer seals it. A test binary wires it in
// place of the Engine book, and nothing of it outlives the process.
type Memory struct {
	mu   sync.Mutex
	text map[string][]byte // by state folder, a line each
}

// Add chains l onto the last whole line held for d's state folder.
func (m *Memory) Add(ctx context.Context, d paths.Dirs, l Line) error {
	if d.State == "" {
		return errNoState
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	text := m.text[d.State]
	whole := text
	if n := len(text); n > 0 && text[n-1] != '\n' {
		// a torn last line is ended, and never chained to
		whole = text[:bytes.LastIndexByte(text, '\n')+1]
		text = append(text, '\n')
	}
	var last []byte
	if trimmed := bytes.TrimSuffix(whole, []byte{'\n'}); len(trimmed) > 0 {
		last = trimmed[bytes.LastIndexByte(trimmed, '\n')+1:]
	}
	b, err := chained(last, l)
	if err != nil {
		return err
	}
	if m.text == nil {
		m.text = map[string][]byte{}
	}
	m.text[d.State] = append(append(text, b...), '\n')
	return nil
}

// Lines is the lines held for d's state folder of project, oldest first,
// or every one where project is "".
func (m *Memory) Lines(d paths.Dirs, project string) ([]Line, int, error) {
	if d.State == "" {
		return nil, 0, errNoState
	}
	c := chainText(m.held(d))
	if project == "" {
		return c.lines, c.bad, nil
	}
	return slices.DeleteFunc(c.lines, func(l Line) bool { return l.Project != project }), c.bad, nil
}

// Feed notes in store what the lines held for d's state folder say past
// where store holds them: every fleet's, as they are one chain here.
func (m *Memory) Feed(ctx context.Context, store Store, d paths.Dirs, _ string) error {
	if d.State == "" {
		return errNoState
	}
	text := m.held(d)
	if len(text) == 0 {
		return nil
	}
	return feedChain(ctx, store, "memory/"+d.State, text)
}

// held is a copy of the text held for d's state folder.
func (m *Memory) held(d paths.Dirs) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return bytes.Clone(m.text[d.State])
}

// Edit rewrites the text held for d's state folder through change, as a
// person with an editor would rewrite a log: a test's way to plant a chain
// an older skein left, or to break one.
func (m *Memory) Edit(d paths.Dirs, change func(text []byte) []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.text == nil {
		m.text = map[string][]byte{}
	}
	m.text[d.State] = change(bytes.Clone(m.text[d.State]))
}
