package cmd

// What the app reads only when a person opens its page, since it takes long:
// the size of each folder machine.toml's [disk] watch lists, and each fleet's
// history checked whole.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/ledgercheck"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// diskPage is what skein prune would free and why each other folder stays,
// with its own command to delete, then the folders machine.toml's [disk] watch
// lists, each read once the page is opened.
func (s *appSource) diskPage(edge string) *tui.MacPage {
	page := &tui.MacPage{Edge: edge, Typed: names.Tool + " " + names.Prune}
	page.Meanwhile = []tui.MacLine{{Text: "Reading what prune would free…", Dim: true}}
	page.Slow = func(ctx context.Context) []tui.MacLine {
		return append(s.pruneLines(ctx), s.watched(ctx)...)
	}
	return page
}

// watched is the folders machine.toml's [disk] watch lists, sized. skein names
// no folder itself.
func (s *appSource) watched(ctx context.Context) []tui.MacLine {
	mc, err := thisMachineConfig(s.d)
	switch folders := mc.Watch(); {
	case err != nil:
		return []tui.MacLine{{}, {Text: "The folders to watch are unread: " + account.Pathless(err)}}
	case len(folders) == 0:
		return nil
	default:
		head := []tui.MacLine{{}, {Text: "machine.toml lists these in [disk] watch. skein never cleans them.", Dim: true}}
		return append(head, watchedLines(ctx, folders, prune.WatchedSize, s.d.Tilde)...)
	}
}

// watchedLines is a line for each of folders: its size, then where it is. The
// ones not reached before ctx ended are unread, never left out (R5).
func watchedLines(ctx context.Context, folders []string, size, shown func(string) string) []tui.MacLine {
	var out []tui.MacLine
	for _, dir := range folders {
		says := "not read: it took too long"
		if ctx.Err() == nil {
			says = size(dir)
		}
		out = append(out, tui.MacLine{Text: fmt.Sprintf("%-14s   %s", says, shown(dir))})
	}
	return out
}

// histories is each fleet's history as skein fleet history --check checks it, a line each:
// whole, or where it breaks, or why it was not read.
func (s *appSource) histories(ctx context.Context) []tui.MacLine {
	out := []tui.MacLine{{}, {Text: "History, checked line by line", Dim: true}}
	projects, err := s.projects()
	if err != nil {
		return append(out, tui.MacLine{Text: "unread: " + cause(err)})
	}
	width := 0
	for _, p := range projects {
		width = max(width, len(p.Name))
	}
	for _, p := range projects {
		says, bad := s.history(ctx, p.Name)
		out = append(out, tui.MacLine{Text: fmt.Sprintf("%-*s   %s", width, p.Name, says), Attn: bad})
	}
	return out
}

// history is one fleet's, and whether it needs a look.
func (s *appSource) history(ctx context.Context, fleet string) (says string, bad bool) {
	if EngineLedger == nil {
		return "unread: " + errNoEngineHere.Error(), false
	}
	chains, err := ledgercheck.Check(ctx, EngineLedger(s.d.State), fleet, "")
	rep := ledgercheck.Summary(fleet, chains)
	if err == nil && anchoring.Door != nil {
		err = ledgercheck.Anchored(ctx, anchoring.Door(s.d.State), rep, chains)
	}
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		return "unread: " + engineOff, false
	case errors.Is(err, context.DeadlineExceeded):
		return "unread: it took too long", false
	case err != nil:
		return "unread: " + account.Pathless(err), false
	}
	return historyWords(rep)
}

// historyWords is a checked history in one line: how many lines it holds, or
// each computer's chain that does not hold, and what says more.
func historyWords(rep ledgercheck.Report) (says string, bad bool) {
	lines := 0
	var broken []string
	for _, c := range rep.Chains {
		lines += c.Lines
		if c.Breaks != nil {
			broken = append(broken, fmt.Sprintf("changed at line %d on %s", c.Breaks.Line, c.Machine))
			continue
		}
		for _, a := range c.Anchors {
			if !a.Holds {
				broken = append(broken, fmt.Sprintf("changed since %s on %s", a.At.In(time.Local).Format("2 Jan 15:04"), c.Machine))
				break
			}
		}
	}
	switch {
	case len(broken) > 0:
		return strings.Join(broken, ", ") + " · " + names.Tool + " " + names.History + " --check --fleet " + rep.Project + " says more", true
	case lines == 0:
		return "no lines yet", false
	}
	return "whole, " + plural(lines, "line", "lines"), false
}
