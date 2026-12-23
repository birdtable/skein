package prune

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"

	"github.com/birdtable/skein/internal/facts/agentdir"
)

// A Held is what one agent's scratch and tmp take on the disk.
type Held struct {
	Agent string `json:"agent"`
	Bytes int64  `json:"bytes"`
	// Entries is how many files and folders it walked.
	Entries int `json:"entries,omitempty"`
	// AtLeast is set when the cap on entries, or an item that could not be
	// read, left part of it out (R5).
	AtLeast bool `json:"atLeast,omitempty"`
	// Largest are its biggest items, biggest first.
	Largest []Part `json:"largest,omitempty"`
	Unread  string `json:"unread,omitempty"`
}

// A Part is one entry of scratch or tmp, named from the agent's folder.
type Part struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// largest is how many items a Held names.
const largest = 3

// Measure is what each agent folder under agents holds in scratch and tmp,
// biggest first, walking at most maxEntries entries an agent. It reads and
// changes nothing. Once ctx ends it reads no further item.
func Measure(ctx context.Context, agents string, maxEntries int) ([]Held, error) {
	ents, err := agentdir.List(agents)
	if err != nil {
		return nil, err
	}
	var out []Held
	for _, e := range ents {
		if !e.Dir {
			continue
		}
		h := measure(ctx, filepath.Join(agents, e.Name), maxEntries)
		h.Agent = e.Name
		out = append(out, h)
	}
	slices.SortStableFunc(out, func(a, b Held) int { return cmp.Compare(b.Bytes, a.Bytes) })
	return out, nil
}

func measure(ctx context.Context, dir string, left int) Held {
	var h Held
	limit := left
	missed := func(err error) { h.AtLeast, h.Unread = true, err.Error() }
	for _, sub := range held() {
		ents, err := agentdir.List(filepath.Join(dir, sub))
		if err != nil {
			missed(err)
			continue
		}
		for _, e := range ents {
			if left <= 0 || ctx.Err() != nil {
				h.AtLeast = true
				break
			}
			s, err := agentdir.Size(filepath.Join(dir, sub, e.Name), left-1)
			if err != nil {
				missed(err)
				continue
			}
			// a folder's own name is one entry beside what it holds
			left -= s.Entries
			if e.Dir {
				left--
			}
			h.Bytes += s.Bytes
			h.AtLeast = h.AtLeast || s.AtLeast
			h.Largest = append(h.Largest, Part{Name: sub + "/" + e.Name, Bytes: s.Bytes})
		}
	}
	h.Entries = limit - left
	slices.SortStableFunc(h.Largest, func(a, b Part) int { return cmp.Compare(b.Bytes, a.Bytes) })
	h.Largest = h.Largest[:min(len(h.Largest), largest)]
	return h
}
