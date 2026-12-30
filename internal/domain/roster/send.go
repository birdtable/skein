package roster

import (
	"strings"
	"time"
)

// A Send is the roster's [send] table: how a wake for notes meets the
// fleet's turn.
type Send struct {
	// Wait is how long send --held, and a send to a fleet with no loop, wait
	// for the fleet's turn, which a round or another command holds, before
	// they leave the note to the next round: "" for DefaultSendWait.
	Wait string `toml:"wait"`
}

// DefaultSendWait is [send] wait unset: long enough for a busy round to
// end, short of the Engine's own bound on a command (spec.EngineCommandBound).
const DefaultSendWait = 30 * time.Second

// MaxSendWait is the longest [send] wait may be: the rest of the Engine's
// minute on a command is the read and the delivery after the turn.
const MaxSendWait = 45 * time.Second

// SendWait is how long a wake for notes waits for the fleet's turn.
func (f *Formation) SendWait() time.Duration {
	if f.Send != nil {
		if d, ok := ParseDuration(f.Send.Wait); ok {
			return d
		}
	}
	return DefaultSendWait
}

// checkSend is [send]'s findings, each with its line.
func (f *Formation) checkSend(bad func(line int, format string, a ...any)) {
	if f.Send == nil {
		return
	}
	if f.Send.Wait == Never {
		bad(f.line("send.wait"), "[send] wait can't be never: a send that waits for ever holds its sender. Leave it out for the default, %s", DefaultSendWait)
		return
	}
	if err := checkDuration(f.Send.Wait); err != nil {
		bad(f.line("send.wait"), "[send] wait %v", strings.Replace(err.Error(), ", or never", "", 1))
	} else if d, ok := ParseDuration(f.Send.Wait); ok && d > MaxSendWait {
		bad(f.line("send.wait"), "[send] wait %q is over %s, the Engine's minute on a command less the delivery", f.Send.Wait, MaxSendWait)
	}
}
