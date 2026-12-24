package engine

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// atLogin is whether the Engine starts at login, in words.
func atLogin(on bool) string {
	if on {
		return "start at login is on"
	}
	return "start at login is off"
}

// Stays is how the running Engine was started, at login or by hand, and why
// it stays up, or when it stops by itself. Whether it starts at login is the
// setting's to say, which a run started by hand does not show.
func Stays(run spec.EngineOwnRun) string {
	const byHand = "started by hand"
	switch {
	case run.AtLogin:
		return "started at login, so it stays up"
	case run.NeededBy != "":
		return byHand + "; it stays up for this: " + run.NeededBy
	case run.RestsAt != nil:
		return byHand + "; nothing needs it, so it stops at " + run.RestsAt.Local().Format("15:04")
	}
	return byHand
}

// WhyDown is whether the stopped Engine starts at login, login, and how its
// last run ended, as spec.EngineTraces' LastStop answered: "" where none
// ran here.
func WhyDown(s spec.EngineStop, ran bool, err error, login bool) string {
	if err != nil {
		return "why it is down is unread: " + err.Error()
	}
	if !ran {
		return ""
	}
	at, w := s.At.Local().Format("2 Jan 15:04"), atLogin(login)+"; "
	if s.Restart {
		return w + "a restart stopped it at " + at + ", and it has not come up again"
	}
	switch s.Reason {
	case spec.EngineStopRested:
		return w + "it stopped by itself at " + at + ", since nothing had needed it for " + s.After + ". The next command that needs it starts it"
	case spec.EngineStopCommand:
		return w + "a command stopped it at " + at
	case spec.EngineStopSignal:
		return w + "it was told to stop at " + at
	case spec.EngineStopReplaced:
		return w + "it stopped at " + at + ", since its program was replaced"
	case spec.EngineStopFailed:
		return w + "it failed at " + at
	}
	return w + "it started at " + at + " and ended without saying why"
}

// iso is t in UTC as the JSON says a time, "" for nil.
func iso(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
