package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The worker samples each running agent's process tree once each SampleEvery,
// adding its processes' footprints: a process whose footprint can't be read
// is counted unread and adds nothing, a tree with none read, or not read at
// all, gets no sample and is said, and a round inside the gap writes none.
//
// What it costs when this fails: the morning report has no resource sample
// and says so every night, or sums a 0 for a tree it could not read.
func TestTheWorkerSamplesEachRunningAgentOncePerGap(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	var put []spec.SpoolEvent
	s := &Sampler{Project: "acme", Now: func() time.Time { return now },
		Tree: func(root int) ([]int, error) {
			if root == 3 {
				return nil, errors.New("table unread")
			}
			return []int{root, root + 1}, nil
		},
		Footprint: func(pid int) (int64, error) {
			switch pid {
			case 11: // root 10's child
				return 0, errors.New("gone")
			case 20, 21: // root 20: both unread
				return 0, errors.New("not ours")
			}
			return int64(pid) * 100, nil
		},
		Put: func(_ context.Context, e spec.SpoolEvent) error { put = append(put, e); return nil }}
	run := []Running{{"builder-2", 10}, {"hub", 3}, {"fixer", 20}}

	err := s.Round(t.Context(), run)
	if err == nil {
		t.Error("the trees that could not be read are said")
	}
	if len(put) != 1 || put[0].Agent != "builder-2" || put[0].Kind != spec.SpoolSample || put[0].Project != "acme" || !put[0].TS.Equal(now) {
		t.Fatalf("one sample, of builder-2: %+v", put)
	}
	if d := put[0].Data; d["footprint"] != int64(1000) || d["processes"] != 1 || d["unread"] != 1 {
		t.Errorf("builder-2's sample = %v, want footprint 1000 of 1 process, 1 unread", d)
	}

	now = now.Add(SampleEvery - time.Second)
	if err := s.Round(t.Context(), run); err != nil || len(put) != 1 {
		t.Errorf("a round inside the gap samples nothing: %+v, %v", put, err)
	}
	now = now.Add(time.Second)
	_ = s.Round(t.Context(), run) //nolint:errcheck // the unread trees are said, and this one is not asked
	if len(put) != 2 {
		t.Errorf("a round a gap after the first samples again: %d samples", len(put))
	}
}
