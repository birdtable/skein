package reasons

// A Token is why a run ended where it did, in one word a script reads: a
// failure's last line names one, the CLI's and the hook's alike.
// What each retries and means is domain/words', which says the line.
type Token string

// The causes a command's ending names.
const (
	CauseStartFailed   = Token("start_failed")   // a start was tried and did not take
	CauseQueued        = Token("queued")         // a guard holds the start, which waits its turn
	CauseUnsavedWork   = Token("unsaved_work")   // a stop hook found work not saved (R3)
	CauseNoName        = Token("no_name")        // the command needs a name and was given none
	CauseRenamed       = Token("renamed")        // what was typed is gone, and the line says what to type
	CauseNeedsYes      = Token("needs_yes")      // it asks first, and nobody was there to say yes
	CauseAgentsRunning = Token("agents_running") // it needs an agent down first, and one runs
	CauseNotIdle       = Token("not_idle")       // it needs an agent idle at its prompt, and it is not
	CauseFleetMoved    = Token("fleet_moved")    // the fleet is not the one the plan was made from
)

// The causes of a call that wanted the Engine's answer and did not get it: a
// tool call the hook refused, or a command that goes through the Engine.
const (
	CauseEngineDown       = Token("engine_down")       // nothing holds the Engine's lock: it does not run
	CauseEngineRested     = Token("engine_rested")     // the same, and its last run ended itself with nothing that needed it
	CauseEngineRestarting = Token("engine_restarting") // it held its lock and took no call for the whole wait
	CauseEngineSlow       = Token("engine_slow")       // it gave no answer in time
	CauseEngineFailed     = Token("engine_failed")     // the call to it failed, and not for time
	CauseEngineUnread     = Token("engine_unread")     // no answer in time, and whether it runs was not read
	CauseDoorMismatch     = Token("door_mismatch")     // it and the asker do not speak one door
	CauseDatabaseDown     = Token("database_down")     // no skein-database answers
	CauseNotSetUp         = Token("not_set_up")        // it keeps no database for the fleet on this machine
	CauseEventUnread      = Token("event_unread")      // the runtime's event could not be read, so nothing was asked
)

// One per kind of failing ending, for a failure whose cause no step named.
const (
	CauseFailed   = Token("failed")
	CauseUsage    = Token("usage")
	CauseBusy     = Token("busy")
	CauseNotReady = Token("not_ready")
	CauseRefused  = Token("refused")
	CauseDeclined = Token("declined")
)
