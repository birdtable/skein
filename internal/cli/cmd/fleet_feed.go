package cmd

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/engine/host/capture"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineFacts is a fleet's facts through skein-engine's socket under the
// state folder, which cmd/skein registers; nil feeds none.
var EngineFacts func(state string) spec.FactRows //nolint:gochecknoglobals // the binary's wiring, as EngineReads

// newCapture is the worker's feed of its fleet's transcripts, nil where no
// Engine or no runtime is wired.
func newCapture(ctx context.Context, fl *crew) *capture.Feed {
	rd, err := spec.WiredTranscripts()
	if EngineFacts == nil || err != nil {
		return nil
	}
	return capture.New(ctx, capture.Options{Project: fl.Roster.Project, Rows: EngineFacts(fl.Dirs.State), Reader: rd,
		Machine: event.LocalMachine(), Bound: func() time.Duration { return fl.Roster.FeedFor() }, Now: fl.Now})
}

// feedRound is one pass of feed over the agents' folders, what it left
// unread kept in the round's status.
func feedRound(ctx context.Context, feed *capture.Feed, fl *crew) {
	if feed == nil {
		return
	}
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return
	}
	cands, _ := candidates(ctx, fl.Dirs, fl.Roster)
	var agents []capture.Agent
	for _, c := range cands {
		if c.Dir != "" {
			agents = append(agents, capture.Agent{Name: c.Agent, Folders: rd.Folders(statusread.HomeDirs(fl.Homes), c.Dir, transcriptOf(c.Binding))})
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
