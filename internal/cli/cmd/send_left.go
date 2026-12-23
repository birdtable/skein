package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// leftHeld writes the ledger line for a note send posted and did not wake
// the agent for, with the reason send refused with. The refusal is on the
// sender's screen alone, and a reviewer or lander that does not read it
// would otherwise leave "sent" as the note's last line. A --json run says it
// held. A dry run posted no note, and writes none (R1).
func leftHeld(ctx context.Context, d paths.Dirs, project, agent, why string) {
	if con.DryRun() {
		return
	}
	saysHeld(agent)
	_ = ledger.AppendContext(ctx, d, ledger.NoteLeftLine(fleetNow(), project, agent, why, callerOf(ctx))) //nolint:errcheck // the note is in the inbox either way; this is its record
}

// saysHeld tells a --json run that a note for agent waits in its inbox.
func saysHeld(agent string) { ui.AddOutcome(agent, ui.ResultHeld, reasons.CauseNotReady) }
