package hook

import (
	"context"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Brief is app/hooks's brief for agent, with the edge's reads.
func Brief(ctx context.Context, p *Project, agent string, d Deps) string {
	return hooks.Brief(ctx, p, agent, briefReads(d.Deps))
}

// Gather is app/hooks's brief input for agent, with the edge's reads.
func Gather(ctx context.Context, p *Project, agent string, d Deps) (brief.Input, bool) {
	return hooks.Gather(ctx, p, agent, briefReads(d.Deps))
}

// BriefDeps are the machine's stores for a brief under d, with the edge's
// reads: what skein brief hands hooks.Brief.
func BriefDeps(d paths.Dirs) hooks.Deps { return briefReads(Machine(d).Deps) }

// briefReads is d with the brief's reads below the application filled
// where they are not: the instruction files from disk, each clone's last
// failed fetch through gitread, and the run log through d.Runs.
func briefReads(d hooks.Deps) hooks.Deps {
	if d.ReadFile == nil {
		d.ReadFile = os.ReadFile
	}
	if d.FetchFailed == nil {
		d.FetchFailed = fetchFailed
	}
	if d.RunLog == nil && d.Runs != nil {
		runs, dirs := d.Runs, d.Dirs
		d.RunLog = func(ctx context.Context, f *formation.Formation, r formation.Runs, team, agent string) hooks.RunLog {
			return runLog(ctx, dirs, runs, f, r, team, agent)
		}
	}
	return d
}

// runLog is what the brief says of agent's run log: the newest of team's
// logs at r, read through runs from the default branch, and its NOW line.
func runLog(ctx context.Context, d paths.Dirs, runs func(*formation.Formation, formation.Runs) (spec.RunSource, error), f *formation.Formation, r formation.Runs, team, agent string) hooks.RunLog {
	var l hooks.RunLog
	src, err := runs(f, r)
	if err != nil {
		l.Err = err.Error()
		return l
	}
	l.Where = src.Where()
	files, err := src.Files(ctx)
	if st, ok := runlog.StaleOf(err); ok {
		l.Note, err = st.Error(), nil
	}
	if err != nil {
		l.Err = err.Error()
		return l
	}
	l.Log = runlog.Newest(files, r.Folder(), team)
	if l.Log == "" {
		l.Err = "no run log under " + r.Folder() + " in " + src.Where()
		return l
	}
	now, ok, err := leftOff(ctx, d, src, files, f.Project, agent)
	switch {
	case err != nil:
		l.NowErr = err.Error()
	case ok:
		l.Now = now.Text + "  (" + now.Where() + ")"
	}
	return l
}

// leftOff is agent's newest NOW line, or, where it has none, the newest it wrote under
// the last name it had that has one. A former name may be another agent's since, so its
// logs after the day of the rename are not read: only a line the other wrote on that
// same day could be taken for this agent's.
func leftOff(ctx context.Context, d paths.Dirs, src spec.RunSource, files []string, project, agent string) (runlog.Line, bool, error) {
	now, ok, err := runlog.Now(ctx, src, files, agent)
	if ok || err != nil {
		return now, ok, err
	}
	dir, err := d.Agent(project, agent)
	if err != nil {
		return runlog.Line{}, false, err
	}
	names, err := agentdir.FormerNames(dir)
	if err != nil {
		return runlog.Line{}, false, fmt.Errorf("the names it had before: %w", err)
	}
	for _, was := range names {
		if now, ok, err = runlog.Now(ctx, src, runlog.Until(files, was.Until), was.Name); ok || err != nil {
			return now, ok, err
		}
	}
	return runlog.Line{}, false, nil
}

// fetchFailed is the brief's line for clone when its last fetch failed.
func fetchFailed(clone string) (string, bool) {
	ff, ok := gitread.ReadFetchFailure(clone)
	if !ok {
		return "", false
	}
	return ff.Line(clone), true
}
