package orca

// What Orca holds, split by skein's record: its own, and a person's.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// List is every terminal Orca holds that skein has a record of making for
// project. With no record there is nothing of skein's to ask Orca about.
func (l *Launcher) List(ctx context.Context, project string) ([]spec.Handle, error) {
	all, err := l.labelled(ctx, project)
	hs := make([]spec.Handle, 0, len(all))
	for _, a := range all {
		hs = append(hs, a.Handle)
	}
	return hs, err
}

// ListAll is List over every project, for the machine cap.
func (l *Launcher) ListAll(ctx context.Context) ([]spec.Labelled, error) {
	return l.labelled(ctx, "")
}

func (l *Launcher) labelled(ctx context.Context, project string) ([]spec.Labelled, error) {
	recs, err := l.all(project)
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	ts, err := l.terminals(ctx)
	if err != nil {
		return nil, err
	}
	var out []spec.Labelled
	for _, p := range sorted(recs) {
		for _, agent := range sorted(recs[p]) {
			m := recs[p][agent].marks
			live, err := l.alive(m)
			if err != nil {
				return nil, err
			}
			held := slices.ContainsFunc(ts, func(t terminal) bool { return t.Handle == m.Handle && t.Incarnation == m.Incarnation })
			switch {
			case held != (live == spec.Yes):
				return nil, fmt.Errorf("orca and the process table disagree on %s's terminal %s, pid %d, so it is unread", agent, m.Handle, m.PID)
			case held:
				out = append(out, spec.Labelled{Project: p, Handle: spec.NewHandle(l.Name(), agent, m.Handle, handleState{Project: p, marks: m})})
			}
		}
	}
	return out, nil
}

// Outside is every terminal Orca holds that no record of skein's names,
// whichever project asks: Orca has no label to say whose it is. Its title is
// shown to a person and read for nothing else.
func (l *Launcher) Outside(ctx context.Context, _ string) ([]spec.Outside, error) {
	recs, err := l.all("")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(l.Name()), err)
	}
	ts, err := l.terminals(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(l.Name()), err)
	}
	ours := map[string]string{}
	for _, agents := range recs {
		for _, r := range agents {
			ours[r.Handle] = r.Incarnation
		}
	}
	out := []spec.Outside{}
	for _, t := range ts {
		if i, ok := ours[t.Handle]; !ok || i != t.Incarnation {
			out = append(out, spec.Outside{Launcher: l.Name(), Key: t.Handle, Name: cmp.Or(t.Title, t.Handle)})
		}
	}
	slices.SortStableFunc(out, func(a, b spec.Outside) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// CloseSettled is Close after R3's check: a session whose Settled says it is
// not clean, pushed and stood down is refused with ErrNotSettled.
func (l *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, proof spec.Settled) error {
	return spec.CloseSettledOf(ctx, l, h, grace, proof)
}

// CloseDead closes h only where it reads as gone, and refuses a live or
// unread one with ErrNotDead, touching nothing (R3).
func (l *Launcher) CloseDead(ctx context.Context, h spec.Handle) error {
	return spec.CloseDeadOf(ctx, l, h)
}

// Open is the line that shows h in Orca. It runs nothing.
func (l *Launcher) Open(h spec.Handle) (spec.Command, bool) {
	if h.Launcher != l.Name() || h.Key == "" {
		return spec.Command{}, false
	}
	return spec.Command{Argv: []string{program, "terminal", "focus", "--terminal", h.Key, "--environment", "local"}}, true
}
