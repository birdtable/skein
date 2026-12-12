package engine

// The Engine's worker records what each running agent holds of the machine,
// one sample event each SampleEvery, which the morning report sums by role
// as a peak. A reading that fails is said and not made up: an agent whose
// process tree could not be read has no sample that time, never a 0 (R5),
// and the next one tries again (R9).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keyUnread is the data key of how many processes of a tree gave no footprint.
const keyUnread = "unread"

// The data keys of a sample's CPU seconds since the one before: all the
// agent's processes, and those outside a `skein job`.
const (
	KeyCPU        = "cpu_s"
	KeyCPUOutside = "cpu_outside_s"
)

// SampleEvery is how often the worker samples the running agents.
const SampleEvery = 5 * time.Minute

// A Running is an agent's live session: its process, the root of the tree
// its memory is counted over.
type Running struct {
	Agent string
	PID   int
}

// A Sampler writes a sample event for each running agent it is handed, at
// most once each Every.
type Sampler struct {
	Project string
	// Every is the gap between two samples, SampleEvery where zero.
	Every time.Duration
	Now   func() time.Time
	// Tree is the pids of the process root and every process below it.
	Tree func(root int) ([]int, error)
	// Footprint is a process's memory by the figure the system sums.
	Footprint func(pid int) (int64, error)
	// Put records e.
	Put func(ctx context.Context, e spec.SpoolEvent) error

	last time.Time
}

// Round samples running if the last round that did was Every ago or more,
// and says each agent it could not sample.
func (s *Sampler) Round(ctx context.Context, running []Running) error {
	now := s.Now().UTC()
	every := s.Every
	if every == 0 {
		every = SampleEvery
	}
	if !s.last.IsZero() && now.Sub(s.last) < every {
		return nil
	}
	s.last = now
	var errs []error
	for _, r := range running {
		sum, n, unread, err := s.sum(r.PID)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Agent, err))
			continue
		}
		e := spec.SpoolEvent{TS: now, Project: s.Project, Agent: r.Agent, Kind: spec.SpoolSample, Src: "engine",
			Data: map[string]any{"footprint": sum, "processes": n, keyUnread: unread}}
		if err := s.Put(ctx, e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Agent, err))
		}
	}
	return errors.Join(errs...)
}

// sum is the footprints of root's tree added, how many processes it read
// and how many it could not: a tree with none read is an error.
func (s *Sampler) sum(root int) (total int64, read, unread int, err error) {
	pids, err := s.Tree(root)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("its process tree was not read: %w", err)
	}
	for _, pid := range pids {
		b, err := s.Footprint(pid)
		if err != nil {
			unread++
			continue
		}
		total += b
		read++
	}
	if read == 0 {
		return 0, 0, unread, errors.New("no process of its tree gave a footprint")
	}
	return total, read, unread, nil
}

// NewSampler is a Sampler of project that reads each agent's process tree
// through procs and its memory through footprint, and records through put.
func NewSampler(project string, now func() time.Time, procs spec.Processes, footprint func(pid int) (int64, error),
	put func(ctx context.Context, e spec.SpoolEvent) error) *Sampler {
	return &Sampler{Project: project, Now: now, Footprint: footprint, Put: put,
		Tree: func(root int) ([]int, error) {
			tree, err := procs.Tree(root)
			pids := make([]int, 0, len(tree))
			for _, p := range tree {
				pids = append(pids, p.PID)
			}
			return pids, err
		}}
}
