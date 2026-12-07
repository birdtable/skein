// Package fake is spec.Notices in memory, for tests and until the fleet's
// database keeps the rows: it refuses a second row on the key as a
// database's primary key does, and counts the rows it was given.
package fake

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Notices are the rows, in memory.
type Notices struct {
	mu   sync.Mutex
	rows map[key]spec.Notice
}

var _ spec.Notices = (*Notices)(nil)

// key is a row's primary key.
type key struct {
	project, ask, channel, to string
	step                      int
}

func keyOf(n spec.Notice) key { return key{n.Project, n.Ask, n.Channel, n.To, n.Step} }

// New is an empty store.
func New() *Notices { return &Notices{rows: map[key]spec.Notice{}} }

// AddNotice adds n, or refuses it where a row has its key.
func (s *Notices) AddNotice(_ context.Context, n spec.Notice) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rows[keyOf(n)]; ok {
		return fmt.Errorf("%w: %s step %d to %s on %s", spec.ErrNoticeExists, n.Ask, n.Step, n.To, n.Channel)
	}
	s.rows[keyOf(n)] = n
	return nil
}

// PutNotice writes n over its row; a row that is not there is refused.
func (s *Notices) PutNotice(_ context.Context, n spec.Notice) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rows[keyOf(n)]; !ok {
		return fmt.Errorf("no notice for %s step %d on %s", n.Ask, n.Step, n.Channel)
	}
	s.rows[keyOf(n)] = n
	return nil
}

// OpenNotices is project's rows that are not closed, by ask, step, channel and recipient.
func (s *Notices) OpenNotices(_ context.Context, project string) ([]spec.Notice, error) {
	var out []spec.Notice
	for _, n := range s.All() {
		if n.Project == project && n.State != spec.NoticeClosed {
			out = append(out, n)
		}
	}
	return out, nil
}

// All is every row, closed ones among them, by project, ask, step,
// channel and recipient.
func (s *Notices) All() []spec.Notice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]spec.Notice, 0, len(s.rows))
	for _, n := range s.rows {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b spec.Notice) int {
		return cmp.Or(cmp.Compare(a.Project, b.Project), cmp.Compare(a.Ask, b.Ask), cmp.Compare(a.Step, b.Step), cmp.Compare(a.Channel, b.Channel), cmp.Compare(a.To, b.To))
	})
	return out
}
