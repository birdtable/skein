package hooks

import (
	"context"
	"strings"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// LinkDeps are what LastLinks reads: skein's folders, where the agent's
// binding and the run log are, and the last text of a transcript, which
// the runtime's reader gives ("" where it could not be read or holds none).
type LinkDeps struct {
	Dirs     paths.Dirs
	LastText func(path string) string
}

// LastLinks writes the close's line to the run log, and ahead of it the
// references in the closing session's last answer as a line of their own,
// with the close's action and reason: an answer does not die with its
// session (G-602), and the close stays the agent's last line (ClosedSince).
// Only the references are kept, never the answer's words. A transcript that
// can't be read or holds no reference writes the close alone; the close's
// line is the error.
func LastLinks(ctx context.Context, d LinkDeps, closed ledger.Line) error {
	if b, err := bound.Read(ctx, d.Dirs, closed.Project, closed.Agent); err == nil && b.Transcript != "" && d.LastText != nil {
		if links := ledger.Links(d.LastText(b.Transcript)); len(links) > 0 {
			_ = ledger.AppendDone(ctx, d.Dirs, ledger.Line{At: closed.At, Project: closed.Project, Agent: closed.Agent, Action: ledger.LastLinks, Session: b.SessionID, //nolint:errcheck // the close is the work; this is a copy of what the session last said
				Reason: strings.Join(links, " ") + " (last answer of the session that was " + closed.Action + ": " + closed.Reason + ")", By: closed.By})
		}
	}
	return ledger.AppendDone(ctx, d.Dirs, closed)
}
