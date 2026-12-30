package cmd

// What the app says of a fleet at rest: who its start brings up, as the start's
// own dry run plans it, and what its run log says today.

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/runlogs"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// planFleetWithin is the longest the dry run of a fleet's start may take.
const planFleetWithin = time.Minute

// planner is who a start of a fleet brings up, from the dry run of it by run:
// false where that made no plan, or one that could not read what runs. atLogin
// is whether the Engine starts at login.
func planner(run ranSelf, atLogin func(context.Context) (bool, error)) tui.SoonSource {
	return func(ctx context.Context, fleet string) (tui.Soon, bool) {
		out, errs, _, err := run(ctx, names.Argv(names.Up, "--fleet", fleet, "--dry-run", "--json"), planFleetWithin)
		if err != nil && out == "" {
			return tui.Soon{}, false
		}
		p, err := planIn(out, errs)
		if err != nil || p.Blind() {
			return tui.Soon{}, false
		}
		s, ok := soonOf(p)
		if on, err := atLogin(ctx); err == nil {
			s.AtLogin = &on
		}
		return s, ok
	}
}

// soonOf is who p starts now, who follows a lead, who waits for room and who
// starts on a note: false where a start waits for something that is none of
// these, since what follows is not known then.
func soonOf(p plan.Plan) (tui.Soon, bool) {
	var s tui.Soon
	for _, a := range p.Actions {
		switch {
		case a.Starts():
			s.Now = append(s.Now, a.Agent)
			if a.Do == plan.Resume || a.Then == plan.Resume {
				s.Resumes = append(s.Resumes, a.Agent)
			}
		case a.Behind() != "":
			s.Then = append(s.Then, tui.Behind{Agent: a.Agent, Lead: a.Behind()})
		case a.Do == plan.Queued:
			s.Room++
		case a.OnANote():
			s.Later++
		case a.Do == plan.Wait || a.Do == plan.Refused || a.Do == plan.Blocked:
			return tui.Soon{}, false
		}
	}
	return s, true
}

// runLog is the lines of fleet's run log of today, or why they could not be
// read.
func (s *appSource) runLog(ctx context.Context, fleet string) (lines []string, why string) {
	projects, err := s.projects()
	if err != nil {
		return nil, cause(err)
	}
	for _, p := range projects {
		if p.Name == fleet && p.Formation != nil {
			return dayLogOf(ctx, p.Formation, time.Now(), runlogs.SourceWith(s.d, gitread.DefaultBranch{}))
		}
	}
	return nil, "its roster was not read"
}

// dayLogOf is f's run logs of now's day, by the UTC date in their names as they are
// written, each headed by its file where there is more than one.
func dayLogOf(ctx context.Context, f *roster.Formation, now time.Time, open runlogs.Open) (lines []string, why string) {
	logs, errs := runlogs.ReadAll(ctx, f, now, open)
	today := now.UTC().Format(time.DateOnly)
	maps.DeleteFunc(logs, func(file, _ string) bool { return !strings.Contains(file, today) })
	for _, file := range slices.Sorted(maps.Keys(logs)) {
		if len(logs) > 1 {
			lines = append(lines, file)
		}
		lines = append(lines, strings.Split(strings.TrimRight(logs[file], "\n"), "\n")...)
	}
	return lines, strings.Join(errs, "; ")
}
