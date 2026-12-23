package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HookSet gathers what is wrong with the hooks of the agents' repos, read
// through the build's spec.HookReader: a repo shared by several agents
// (their worktrees share the hooks) is one finding naming them all.
// A start is never refused for any of it.
type HookSet struct {
	finds map[string]spec.HookFinding
	who   map[string][]string
	keys  []string
}

// Add reads agent's hooks in dir, on path, the PATH its session will have
// (the roster's env PATH, or that of ctx's environment where that is ""), and notes each
// finding. A folder that is not there yet has no hooks, and a build that
// wired no reader reads none; a repo whose hooks could not be read is said,
// not assumed fine.
func (s *HookSet) Add(ctx context.Context, agent, dir, path string) (unread []string) {
	r, err := spec.WiredHooks()
	if err != nil {
		return nil
	}
	if path == "" {
		e, err := environ.From(ctx)
		if err != nil {
			return []string{fmt.Sprintf("%s: its repo's hooks could not be read: %v", agent, err)}
		}
		path = e.Get("PATH")
	}
	fs, err := r.HookFindings(ctx, dir, path)
	if errors.Is(err, spec.ErrNoFolder) {
		return nil
	}
	if err != nil {
		return []string{fmt.Sprintf("%s: its repo's hooks could not be read: %v", agent, err)}
	}
	if s.finds == nil {
		s.finds, s.who = map[string]spec.HookFinding{}, map[string][]string{}
	}
	for _, f := range fs {
		k := f.Path + "\x00" + f.Kind + "\x00" + f.Need
		if _, ok := s.finds[k]; !ok {
			s.finds[k] = f
			s.keys = append(s.keys, k)
		}
		if !slices.Contains(s.who[k], agent) {
			s.who[k] = append(s.who[k], agent)
		}
	}
	return nil
}

// Lines are the findings in words, one for each, naming the agents it holds
// for. A declared manager whose program is missing and a shim of a manager
// the repo does not track are told apart, since the fix differs: install the
// program, or remove a shim skein never removes itself.
func (s *HookSet) Lines() []string {
	var out []string
	for _, k := range s.keys {
		f, who := s.finds[k], strings.Join(s.who[k], ", ")
		switch f.Kind {
		case spec.HookNeedsProgram:
			out = append(out, fmt.Sprintf("%s: this repo's %s hook needs %s, which is not on their PATH, so the hook fails for want of it and not for the code: install it, or add its folder to the roster's env PATH", who, f.Hook, f.Need))
		case spec.HookOrphanShim:
			tail := ""
			if f.ExitsWithout {
				tail = fmt.Sprintf(" It exits 0 when %s is missing, so it guards nothing.", f.Need)
			}
			out = append(out, fmt.Sprintf("%s: this repo's %s hook is a %s shim and the repo tracks no %s config, so it runs nothing.%s Remove the shim (%s); skein never removes a hook", who, f.Hook, f.Need, f.Need, tail, f.Path))
		case spec.HookInterpreter:
			out = append(out, fmt.Sprintf("%s: this repo's %s hook names %s, which is not on their PATH: install it, or add its folder to the roster's env PATH", who, f.Hook, f.Need))
		case spec.HookNoOp:
			out = append(out, fmt.Sprintf("%s: this repo's %s hook does nothing but exit 0, so it guards nothing (%s)", who, f.Hook, f.Path))
		case spec.HookUnreadable:
			out = append(out, fmt.Sprintf("%s: this repo's %s hook could not be read (%s), and is not assumed fine", who, f.Hook, f.Detail))
		}
	}
	return out
}
