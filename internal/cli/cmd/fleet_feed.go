package cmd

import (
	"context"
	"time"

	appcapture "github.com/birdtable/skein/internal/app/capture"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineFacts is a fleet's facts through skein-engine's socket under the
// state folder, which cmd/skein registers; nil feeds none.
var EngineFacts func(state string) spec.FactRows //nolint:gochecknoglobals // the binary's wiring, as EngineReads

// newCapture is the worker's feed of its fleet's transcripts, nil where no
// Engine or no runtime is wired.
func newCapture(ctx context.Context, fl *crew) *appcapture.Feed {
	rd, err := spec.WiredTranscripts()
	if EngineFacts == nil || err != nil {
		return nil
	}
	return appcapture.New(ctx, appcapture.Options{Project: fl.Roster.Project, Rows: EngineFacts(fl.Dirs.State), Reader: rd,
		Bound: func() time.Duration { return fl.Roster.FeedFor() }, Now: fl.Now, Cache: fl.Dirs.Cache})
}

// feedHeard is heard, with feed begun afresh at a word to read the whole
// fleet again: its database may be a restored one, which holds less of the
// transcripts than feed has read.
func feedHeard(feed *appcapture.Feed, heard func(spec.Moved)) func(spec.Moved) {
	return func(m spec.Moved) {
		if m.Table == "" {
			feed.Afresh()
		}
		heard(m)
	}
}

// feedRound is one pass of feed over the agents' folders, what it left
// unread kept in the round's status.
func feedRound(ctx context.Context, feed *appcapture.Feed, fl *crew) {
	if feed == nil {
		return
	}
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return
	}
	cands, _ := candidates(ctx, fl.Dirs, fl.Roster)
	var agents []appcapture.Agent
	for _, c := range cands {
		if c.Dir != "" && fl.readNow(c.Agent) {
			live := transcriptOf(c.Binding)
			agents = append(agents, appcapture.Agent{Name: c.Agent, Folders: rd.Folders(statusread.HomeDirs(fl.Homes), c.Dir, live), Live: live})
		}
	}
	fl.report.Unread = append(fl.report.Unread, feed.Round(ctx, agents)...)
}

// transcriptOf is the transcript a binding names, "" for none.
func transcriptOf(b *spec.Binding) string {
	if b == nil {
		return ""
	}
	return b.Transcript
}
