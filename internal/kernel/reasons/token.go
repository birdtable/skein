package reasons

// A Token is why a run ended where it did, in one word a script reads: a
// failure's last line names one, the CLI's and the hook's alike.
// What each retries and means is domain/words', which says the line.
type Token string

// The seven causes the design names, then one per kind of failing ending,
// for a failure whose cause no step named.
const (
	CauseStartFailed  = Token("start_failed")
	CauseQueued       = Token("queued")
	CauseUnsavedWork  = Token("unsaved_work")
	CauseNoName       = Token("no_name")
	CauseEngineDown   = Token("engine_down")
	CauseEngineSlow   = Token("engine_slow")
	CauseDoorMismatch = Token("door_mismatch")

	CauseFailed   = Token("failed")
	CauseUsage    = Token("usage")
	CauseBusy     = Token("busy")
	CauseNotReady = Token("not_ready")
	CauseRefused  = Token("refused")
	CauseDeclined = Token("declined")
)
