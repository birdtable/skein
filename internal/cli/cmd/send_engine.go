package cmd

// skein send's way through skein-engine: for a fleet on the Engine's list,
// the note goes to the Engine, whose Host posts it into the agent's inbox
// and keeps its row and its retry; with no answer, send posts it itself.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineMessages is the Engine's delivery of a message, from skein's state
// folder: cmd/skein wires it, and nil posts every note to the inbox.
var EngineMessages func(state string) spec.EngineMessages //nolint:gochecknoglobals // the binary's wiring, as Engine

// engineSendDeadline is the longest send waits for the Engine to take a
// note before it posts the note to the inbox itself.
const engineSendDeadline = 5 * time.Second

// engineTakes is whether a note to fl's agent goes through the Engine: the
// binary wires its delivery, the fleet is on its list, and the note is not
// held for the operator's focus, which only send's own post keeps.
func engineTakes(fl *crew, held bool) bool {
	if held || EngineMessages == nil {
		return false
	}
	on, err := onEngineList(fl.Dirs.State, fl.Roster.Project)
	return err == nil && on
}

// engineTook hands m to the Engine where engineTakes, and is whether it
// took it, saying in one line where it went. An Engine that does not
// answer or refuses is one line saying why, and false: send posts the
// note to the inbox itself, so a note is never lost to the Engine.
func engineTook(fl *crew, held bool, m spec.HostMessage) bool {
	if !engineTakes(fl, held) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), engineSendDeadline) //nolint:forbidigo // the command has no context of its own, as Start's ctx on main
	defer cancel()
	got, err := EngineMessages(fl.Dirs.State).Send(ctx, m)
	switch {
	case err != nil:
		ui.Warn("skein-engine did not take the note, so send posts it to %s's inbox itself: %v", m.To, err)
		return false
	case got.Held != "":
		con.Info("skein-engine took the note and holds it: %s", got.Held)
	default:
		con.Info("skein-engine took the note into %s's session %s", m.To, got.Session)
	}
	return true
}

// post posts m: through the Engine where engineTakes and the Engine takes
// it, else by file, send's own post into the inbox.
func post(fl *crew, held bool, m spec.HostMessage, file func() error) error {
	if engineTook(fl, held, m) {
		return nil
	}
	return file()
}

// wouldPost is a dry run's line for a note from from to to: where it would
// be posted, and by whom.
func wouldPost(fl *crew, held bool, to, from, text string) string {
	if engineTakes(fl, held) {
		return fmt.Sprintf("would hand to skein-engine, whose Host posts it to %s's inbox, from %s: %s", to, from, text)
	}
	return fmt.Sprintf("would post to %s's inbox, from %s: %s", to, from, text)
}
