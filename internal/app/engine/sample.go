package engine

// The Engine's worker records what each running agent holds of the machine,
// one sample event each SampleEvery: its process tree's footprint, which the
// morning report sums by role as a peak, its resident bytes and its CPU time.
// Each is summed only where every process of the tree gave it, and left out of
// the event otherwise, never part of a tree or a 0 (R5). An agent whose tree
// could not be read has no sample that time, and the next one tries again (R9).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keyUnread is the data key of how many processes of a tree gave no footprint.
// An unread process leaves the footprint out of its event.
const keyUnread = "unread"

// SampleEvery is how often the worker samples the running agents.
const SampleEvery = 5 * time.Minute

// A Running is an agent's live session: its process, the root of the tree
// its figures are summed over.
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
	// Tree is the process root and every process below it.
	Tree func(root int) ([]spec.Proc, error)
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
		data, err := s.figures(r.PID)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Agent, err))
			continue
		}
		e := spec.SpoolEvent{TS: now, Project: s.Project, Agent: r.Agent, Kind: spec.SpoolSample, Src: "engine",
			Data: data}
		if err := s.Put(ctx, e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Agent, err))
		}
	}
	return errors.Join(errs...)
}

// figures is what root's tree holds, as a sample's data.
func (s *Sampler) figures(root int) (map[string]any, error) {
	tree, err := s.Tree(root)
	if err != nil {
		return nil, fmt.Errorf("its process tree was not read: %w", err)
	}
	if len(tree) == 0 {
		return nil, errors.New("its process tree has no process")
	}
	var footprint, rss int64
	var cpu time.Duration
	unread, noRSS, noCPU := 0, false, false
	for _, p := range tree {
		b, err := s.Footprint(p.PID)
		if err != nil {
			unread++
		}
		footprint += b
		// a live process holds some memory, so 0 resident bytes is unread
		noRSS = noRSS || p.RSS <= 0
		rss += p.RSS
		noCPU = noCPU || !p.UsedRead
		cpu += p.Used
	}
	data := map[string]any{"processes": len(tree), keyUnread: unread}
	if unread == 0 {
		data["footprint"] = footprint
	}
	if !noRSS {
		data["rss"] = rss
	}
	if !noCPU {
		data["cpu_seconds"] = cpu.Seconds()
	}
	return data, nil
}

// NewSampler is a Sampler of project that reads each agent's process tree
// through procs and its footprint through footprint, and records through put.
func NewSampler(project string, now func() time.Time, procs spec.Processes, footprint func(pid int) (int64, error),
	put func(ctx context.Context, e spec.SpoolEvent) error) *Sampler {
	return &Sampler{Project: project, Now: now, Footprint: footprint, Put: put, Tree: procs.Tree}
}
