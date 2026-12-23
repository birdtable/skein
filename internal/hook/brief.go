package hook

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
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
		reads := d
		d.RunLog = func(ctx context.Context, f *formation.Formation, r formation.Runs, team, agent string) hooks.RunLog {
			return runLog(ctx, reads, f, r, team, agent)
		}
	}
	return d
}

// runLog is what the brief says of agent's run log: the newest of team's
// logs at r, read through d.Runs from the default branch, and its NOW line.
func runLog(ctx context.Context, d hooks.Deps, f *formation.Formation, r formation.Runs, team, agent string) hooks.RunLog {
	var l hooks.RunLog
	src, err := d.Runs(f, r)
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
	now, ok, err := hooks.LeftOff(ctx, d.Dirs, src, files, f.Project, agent)
	switch {
	case err != nil:
		l.NowErr = err.Error()
	case ok:
		l.Now = now.Text + "  (" + now.Where() + ")"
	}
	return l
}

// fetchFailed is the brief's line for clone when its last fetch failed.
func fetchFailed(clone string) (string, bool) {
	ff, ok := gitread.ReadFetchFailure(clone)
	if !ok {
		return "", false
	}
	return ff.Line(clone), true
}
