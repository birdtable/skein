package main

import (
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// leads is the agents the roster at file has report to a person, read as
// the engine asks.
func leads(d paths.Dirs) func(file string) ([]string, error) {
	return func(file string) ([]string, error) {
		f, err := rostertree.LoadRoster(d, file)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, a := range f.Agents {
			if a.Parent() == roster.Operator {
				out = append(out, a.Name)
			}
		}
		return out, nil
	}
}
