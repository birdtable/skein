package spec

import (
	"fmt"
	"slices"
)

// DatabaseMessagesVersion is the version of the messages between the Engine
// and skein-database. It is their own, not the release's or the door's: it
// rises when a message's meaning or shape changes.
const DatabaseMessagesVersion = 3

// DatabaseReads are the reads the Engine asks of its database, each by the
// name its message goes by, which is its port's method. None of them writes,
// so asking twice is asking once.
func DatabaseReads() []string {
	return []string{
		// a fleet's database
		"AgentStates", "AgentsShown", "AnchorState", "Anchors", "AppLooked", "Binding", "Bindings", "Config", "EventPage",
		"EventsHeld", "EventsOfKind", "FactsHeld", "FleetHeldNotes", "Head", "HeldNotes", "HeldStarts",
		"Holds", "HostTimers", "Instance", "Instances", "Jobs", "LastGiven", "LastHooks", "Launch", "Launches",
		"LedgerAfter", "LedgerLines", "LedgerPicked", "NoteNeeded", "OpenNotices", "Probes", "Query", "Queued", "Report",
		"StartedConfig", "StartedConfigs", "Usage", "Waits",
		// the machine's
		"AccountWindows", "DatabaseSizes", "FleetList", "JobRuns", "MachineEventSums", "Projects", "RoomHeld", "RunsOfEngine",
		"UpkeepSettings",
		// either's
		"DatabaseSchema",
	}
}

// DatabaseWrites are the Engine's writes. One sent again is stored once
// (SentWrite) and answers as it first did: the database keeps the answer of a
// write that has one beside the message's number. SealLine's alone is not
// kept twice: the ledger holds the line, and one sent again answers none. A
// refused write stored nothing, so it is made again, and its refusal carries
// what stood in its way.
func DatabaseWrites() []string {
	return []string{
		// a fleet's database
		"AddNotice", "BindSession", "DenyDecision", "DoneQueued", "DropHostTimer", "DropNotes", "DropShown",
		"DropStart", "EndSession", "HandNotes", "HoldMessage", "HoldNote", "HoldQueued", "HoldStart", "MoveBinding",
		"MoveConfigs", "PutAgentRound", "PutAgentState", "PutAnchor", "PutAppLook", "PutBinding", "PutConfig", "PutDecision",
		"PutEvent", "PutEventLater", "PutEvents", "PutEventsLater", "PutFacts", "PutGiven", "PutHolds", "PutHostTimer", "PutInstance",
		"PutLaunch", "PutMessage", "PutNotice", "PutOrchestrator", "PutProbe", "PutQueued", "PutTimer", "PutWait",
		"ReleaseHolds", "RemoveWait", "SealLine", "SeeAgent", "ShowAgents",
		// the machine's
		"CountSend", "ForgetProject", "HandFleet", "HoldRoom", "KeepJobRun", "PutEngineRun", "PutMachineEvents", "PutProject",
		"PutUpkeepSettings", "ReleaseRoom", "ShowAccountWindows", "ShowSlots", "TakeFleet",
	}
}

// DatabaseUpkeep is the upkeep a person orders, or the Engine: the third
// kind of message, neither asked nor stored once by number. Their arguments
// and results:
//
//	Backup(folder string, keep int) DatabaseBackup
//	LastBackup(folder string) DatabaseBackup
//	Compact() Compacted
//	Export(name string) EngineExported
//	Restore(backup string) (kept string)
//	Check() DatabaseChecked
//	StepBack(release string) (version int)
//	Stop(), Upgrade()
func DatabaseUpkeep() []string {
	return []string{"Backup", "Check", "Compact", "Export", "LastBackup", "Restore", "StepBack", "Stop", "Upgrade"}
}

// KnownDatabaseMessage is nil where this side speaks name, and otherwise the
// refusal, with both versions: theirs is the asker's.
func KnownDatabaseMessage(name string, theirs int) error {
	if slices.Contains(DatabaseReads(), name) || slices.Contains(DatabaseWrites(), name) ||
		slices.Contains(DatabaseUpkeep(), name) {
		return nil
	}
	return fmt.Errorf("the database message %q is not known: asked at version %d of the messages, this side speaks version %d",
		name, theirs, DatabaseMessagesVersion)
}
