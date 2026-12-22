package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// leftHeld writes the ledger line for a note send posted and did not wake
// the agent for, with the reason send refused with. The refusal is on the
// sender's screen alone, and a reviewer or lander that does not read it
// would otherwise leave "sent" as the note's last line. A dry run posted no
// note, and writes none (R1).
func leftHeld(ctx context.Context, d paths.Dirs, project, agent, why string) {
	if con.DryRun() {
		return
	}
	_ = ledger.AppendContext(ctx, d, ledger.NoteLeftLine(fleetNow(), project, agent, why, callerOf(ctx))) //nolint:errcheck // the note is in the inbox either way; this is its record
}
