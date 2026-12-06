package lifecycle

// The version names its commit (#1983): a start keeps the roster clone's
// last commit to the roster's files beside its configuration version, so a
// reviewed-change check can ask the forge who approved that commit. The
// commit is not part of the id: the same files on another commit are the
// same version.

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// commitWait bounds the roster's commit read: a rev-list and a status,
// each bounded by the git read on its own.
const commitWait = 15 * time.Second

// WithRoster is r reading its roster's commit through g: the last commit
// to the roster file at roster, skein.md beside it, kinds/ and agents/
// (the files a roster is loaded from). A Recorder without one keeps its versions' commit unread.
func (r *Recorder) WithRoster(g spec.Git, roster string) *Recorder {
	r.git, r.roster = g, roster
	return r
}

// RosterPaths are the roster's files, by their paths under the roster
// file's folder: the roster file itself, skein.md, kinds/ and agents/.
func RosterPaths(roster string) []string {
	return []string{filepath.Base(roster), config.ProjectMD, config.KindsDir, config.AgentsDir}
}

// rosterCommit is the roster's commit, read at its first ask and kept for
// the run: the commit's full name when the roster's files on disk are as it
// holds them, configrecord.Uncommitted when one is changed, staged or new
// since it, and configrecord.Unread when it could not be read (R5).
func (r *Recorder) rosterCommit() string {
	if r.commit != "" {
		return r.commit
	}
	r.commit = configrecord.Unread
	if r.git == nil || r.roster == "" {
		return r.commit
	}
	ctx, cancel := context.WithTimeout(context.Background(), commitWait) //nolint:forbidigo // go.concurrency.1: bounded by commitWait; Apply's Record seam hands in no context
	defer cancel()
	c, err := r.git.LastCommit(ctx, filepath.Dir(r.roster), RosterPaths(r.roster))
	switch {
	case err != nil || c.SHA == "":
	case c.Clean == spec.Yes:
		r.commit = c.SHA
	case c.Clean == spec.No:
		r.commit = configrecord.Uncommitted
	}
	return r.commit
}
