package engine

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A round over two live agents writes a sample event for each: the footprint,
// resident bytes and CPU seconds of its process tree, each summed only where
// every process gave it and left out where one did not. A tree that is not
// read, or has no process, gets no sample and is said, and a round inside the
// gap writes none.
//
// What it costs when this fails: the morning report sums part of a tree as the
// whole of it, or has no sample at all and says so every night.
func TestSampleEvents(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	var put []spec.SpoolEvent
	proc := func(pid int, rss int64) spec.Proc {
		return spec.Proc{PID: pid, RSS: rss, Used: time.Duration(pid) * time.Second, UsedRead: true}
	}
	s := &Sampler{Project: "acme", Now: func() time.Time { return now },
		Tree: func(root int) ([]spec.Proc, error) {
			switch root {
			case 3:
				return nil, errors.New("table unread")
			case 4:
				return nil, nil
			case 30: // its child gave neither resident bytes nor CPU time
				return []spec.Proc{proc(30, 7), {PID: 31}}, nil
			}
			return []spec.Proc{proc(root, int64(root)), proc(root+1, int64(root))}, nil
		},
		Footprint: func(pid int) (int64, error) {
			if pid == 21 {
				return 0, errors.New("gone")
			}
			return int64(pid) * 100, nil
		},
		Put: func(_ context.Context, e spec.SpoolEvent) error { put = append(put, e); return nil }}
	run := []Running{{"builder-2", 10}, {"fixer", 20}}

	if err := s.Round(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	if len(put) != 2 {
		t.Fatalf("two live agents, two sample events: %+v", put)
	}
	for i, want := range []map[string]any{
		{"footprint": int64(2100), "rss": int64(20), "cpu_seconds": 21.0, "processes": 2, keyUnread: 0},
		{"rss": int64(40), "cpu_seconds": 41.0, "processes": 2, keyUnread: 1},
	} {
		e := put[i]
		if e.Agent != run[i].Agent || e.Kind != spec.SpoolSample || e.Project != "acme" || !e.TS.Equal(now) {
			t.Errorf("sample %d = %+v", i, e)
		}
		if !maps.Equal(e.Data, want) {
			t.Errorf("%s's sample = %v, want %v", e.Agent, e.Data, want)
		}
	}

	now = now.Add(SampleEvery - time.Second)
	if err := s.Round(t.Context(), run); err != nil || len(put) != 2 {
		t.Errorf("a round inside the gap samples nothing: %+v, %v", put, err)
	}
	now = now.Add(time.Second)
	put = nil
	err := s.Round(t.Context(), []Running{{"hub", 3}, {"gone", 4}, {"tidy", 30}})
	if err == nil || !strings.Contains(err.Error(), "hub") || !strings.Contains(err.Error(), "gone") {
		t.Errorf("a tree not read and a tree with no process are said: %v", err)
	}
	if len(put) != 1 || !maps.Equal(put[0].Data, map[string]any{"footprint": int64(6100), "processes": 2, keyUnread: 0}) {
		t.Errorf("tidy's sample leaves out what its child did not give: %+v", put)
	}
}
