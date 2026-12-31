package tui

// What a page of This computer reads only once it is opened, since it takes
// long: a walk of whole folders, or a check of a whole history. The rows are
// read every readEvery and never wait for it.

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// slowFor is how long such a reading may take before it is given up.
const slowFor = 2 * time.Minute

// A slowRead is one page's reading: under way, or the lines it gave.
type slowRead struct {
	doing bool
	lines []MacLine
}

// slowMsg is the reading of the page named ended.
type slowMsg struct {
	page  string
	lines []MacLine
}

// readSlow is the command that reads what the page open reads for itself:
// none where it reads nothing, or its reading is still under way.
func (m *Model) readSlow() tea.Cmd {
	p, page, parent := m.page(), m.macPage, m.ctx
	if p == nil || p.Slow == nil || m.macSub != "" || parent == nil || m.macSlow[page].doing {
		return nil
	}
	if m.macSlow == nil {
		m.macSlow = map[string]slowRead{}
	}
	m.macSlow[page] = slowRead{doing: true}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, slowFor)
		defer cancel()
		return slowMsg{page: page, lines: p.Slow(ctx)}
	}
}

// slowLines is what the page p read for itself, or that it is being read.
func (m *Model) slowLines(p *MacPage) []MacLine {
	if p.Slow == nil || m.macSub != "" {
		return nil
	}
	if m.macRun.page == m.macPage && m.macPage != "" {
		return []MacLine{{Text: "Deleting…", Dim: true}}
	}
	if r, ok := m.macSlow[m.macPage]; ok && !r.doing {
		if m.macRun.on == m.macPage && m.macRun.told != "" {
			return slices.Concat([]MacLine{{Text: m.macRun.told}, {}}, r.lines)
		}
		return r.lines
	}
	if len(p.Meanwhile) > 0 {
		return p.Meanwhile
	}
	return []MacLine{{Text: wordReading, Dim: true}}
}
