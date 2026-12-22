package reasons

// A Token is why a run ended where it did, in one word a script reads: a
// failure's last line names one, the CLI's and the hook's alike.
// What each retries and means is domain/words', which says the line.
type Token string

// The causes a tool call the hook refused for want of the Engine's answer
// names.
const (
	CauseEngineDown       = Token("engine_down")       // nothing holds the Engine's lock: it does not run
	CauseEngineRested     = Token("engine_rested")     // the same, and its last run ended itself with nothing that needed it
	CauseEngineRestarting = Token("engine_restarting") // it held its lock and took no call for the whole wait
	CauseEngineSlow       = Token("engine_slow")       // it gave no answer in time
	CauseEngineUnread     = Token("engine_unread")     // no answer in time, and whether it runs was not read
	CauseDoorMismatch     = Token("door_mismatch")     // it and the hook do not speak one door
	CauseNotSetUp         = Token("not_set_up")        // it keeps no database for the fleet on this machine
	CauseEventUnread      = Token("event_unread")      // the runtime's event could not be read, so nothing was asked
)
