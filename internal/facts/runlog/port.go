package runlog

import (
	"context"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Wire wires the run logs, read through remote, as the build's
// spec.RunLogOpener.
func Wire(remote spec.Git) func() {
	return spec.RegisterRunLogOpener(spec.RunLogOpener[*formation.Formation, formation.RunLog](
		func(d paths.Dirs, f *formation.Formation, at formation.RunLog) (spec.RunLogFeed, error) {
			src, err := SourceWith(d, remote)(f, at.Runs)
			if err != nil {
				return nil, err
			}
			return FeedOf(f, at.Repo, src), nil
		}))
}

// FeedOf is the feed of src's run logs, which are repo's, nil for a source
// that can't be indexed.
func FeedOf(f *formation.Formation, repo string, src Source) spec.RunLogFeed {
	ix, ok := src.(Indexed)
	if !ok {
		return nil
	}
	r := ReadingOf(f, repo)
	return func(ctx context.Context, store spec.TranscriptStore) error { return FeedLogs(ctx, store, ix, r) }
}
