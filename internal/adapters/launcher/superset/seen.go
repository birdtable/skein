package superset

import (
	"context"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// seenFor is how long a snapshot answers for every launcher that shares
// it. A watch round makes a launcher for its plan and another for its
// status, and the next round, at least 5 s on, makes both again: under
// that gap, a round's readers share one snapshot and the next round reads
// its own. A terminal that ended within it still reads as held, never as
// gone, so a wrong answer is the cautious one, and a start or a close in
// this process drops it.
const seenFor = 4 * time.Second

// terminalMemory is what the launchers one factory makes know of
// Superset's terminals between them: the last snapshot's live terminals,
// and the answer terminals list gave for each terminal the snapshot did
// not list. A terminal that has ended does not run again, so its answer,
// and its exit code, stand while the snapshots go on not listing it; one a
// snapshot lists again is held, and its answer is dropped.
type terminalMemory struct {
	mu   sync.Mutex
	now  func() time.Time
	at   time.Time
	live map[string]map[string]bool
	gone map[goneKey]goneAnswer
	// listed is every project's workspaces, by id, as a list read at
	// listedAt gave them, for the readers within seenFor (listedWorkspaces).
	listed   map[string]workspace
	listedAt time.Time
}

// goneKey is a terminal of a workspace.
type goneKey struct{ ws, term string }

// goneAnswer is what terminals list said of a terminal that no longer runs.
type goneAnswer struct {
	exited bool
	code   int
}

func (m *terminalMemory) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// mem is the memory s shares with the launchers its factory made, or one
// of its own for a launcher made by hand.
func (s *Launcher) mem() *terminalMemory {
	s.memoOnce.Do(func() {
		if s.memo == nil {
			s.memo = &terminalMemory{}
		}
	})
	return s.memo
}

// seenTerminals is the live terminals by workspace, from a snapshot read
// within seenFor: one process for every session a round asks about, where
// a list a workspace was one each. A snapshot that can't be read is an
// error, and State asks the workspace's list.
func (s *Launcher) seenTerminals(ctx context.Context) (map[string]map[string]bool, error) {
	m := s.mem()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.live != nil && m.clock().Sub(m.at) < seenFor {
		return m.live, nil
	}
	live, err := s.liveTerminals(ctx)
	if err != nil {
		return nil, err
	}
	m.live, m.at = live, m.clock()
	for k := range m.gone {
		if terms, ok := live[k.ws]; !ok || terms[k.term] {
			delete(m.gone, k)
		}
	}
	return live, nil
}

// listedWorkspaces is the workspaces tagged for project, "" every
// project's, for the readers of skein's sessions (List, ListAll), from one
// list of every project's workspaces read within seenFor: a command's plan
// lists its project's and the machine's, which were a list each. A start,
// a close or an archive in this process drops it, as it drops the
// snapshot. A list that fails is not kept, and the next reader asks again.
// Outside, a person's workspaces for R2, lists them fresh.
func (s *Launcher) listedWorkspaces(ctx context.Context, project string) (map[string]workspace, error) {
	m := s.mem()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listed == nil || m.clock().Sub(m.listedAt) >= seenFor {
		all, err := s.workspaces(ctx, "")
		if err != nil {
			return nil, err
		}
		m.listed, m.listedAt = all, m.clock()
	}
	out := map[string]workspace{}
	for id, w := range m.listed {
		if project == "" || w.tagged(Tag(project)) {
			out[id] = w
		}
	}
	return out, nil
}

// forgetSeen drops the kept snapshot and the kept list of workspaces,
// after a call that changes which terminals run or which workspaces stand.
func (s *Launcher) forgetSeen() {
	m := s.mem()
	m.mu.Lock()
	m.live, m.listed = nil, nil
	m.mu.Unlock()
}

// rememberGone keeps hold, what terminals list said of terminal term of
// workspace ws, which the snapshot did not list.
func (m *terminalMemory) rememberGone(ws, term string, hold spec.Holding) {
	a := goneAnswer{exited: hold.Exit != nil}
	if hold.Exit != nil {
		a.code = *hold.Exit
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gone == nil {
		m.gone = map[goneKey]goneAnswer{}
	}
	m.gone[goneKey{ws, term}] = a
}

// goneAnswer is the answer kept for terminal term of workspace ws, if one is.
func (m *terminalMemory) goneAnswer(ws, term string) (spec.Holding, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.gone[goneKey{ws, term}]
	if !ok {
		return spec.Holding{}, false
	}
	hold := spec.Holding{Is: spec.HoldGone}
	if a.exited {
		code := a.code
		hold.Exit = &code
	}
	return hold, true
}
