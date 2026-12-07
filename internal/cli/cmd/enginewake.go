package cmd

// A person's command that needs the Engine starts it where it is down, as
// up and start do (wakeEngine), and says so. An agent's command and a dry
// run start nothing, and the hook never asks.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// ownRound is what up and start do where the Engine does not answer.
const ownRound = "this command runs its own round"

// woke is client, a client of the Engine's, once a person's command has
// found the Engine up or had it started (wakeEngine): otherwise is what is
// said where it is not, what the command does without it.
func woke[T any](ctx context.Context, d paths.Dirs, project, otherwise string, client T) T {
	if _, _, down := wakeEngine(ctx, d, project, otherwise); down != nil {
		con.Info("%s", con.Attn(down.Error()+", so "+otherwise))
	}
	return client
}
