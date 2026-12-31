package spec

import (
	"fmt"
	"slices"
)

// DatabaseMessagesVersion is the version of the messages between the Engine
// and skein-database. It is their own, not the release's or the door's: it
// rises when a message's meaning or shape changes.
const DatabaseMessagesVersion = 1

// DatabaseReads are the reads the Engine asks of its database, each by the
// name its message goes by, which is its port's method. None of them writes,
// so asking twice is asking once.
func DatabaseReads() []string {
	return []string{
		// a fleet's database
		"AgentStates", "AgentsShown", "AnchorState", "Anchors", "AppLooked", "Binding", "Bindings", "Config", "EventPage",
		"EventsHeld", "EventsOfKind", "FactsHeld", "FleetHeldNotes", "Head", "HeldNotes", "HeldStarts",
		"Holds", "HostTimers", "Instance", "Instances", "Jobs", "LastGiven", "LastHooks", "Launch",
		"LedgerAfter", "LedgerLines", "LedgerPicked", "OpenNotices", "Probes", "Query", "Queued", "Report",
		"StartedConfig", "Usage", "Waits",
		// the machine's
		"DatabaseSizes", "FleetList", "JobRuns", "MachineEventSums", "Projects", "RoomHeld", "RunsOfEngine",
		"UpkeepSettings",
		// either's
		"DatabaseSchema",
	}
}

// DatabaseWrites are the Engine's writes that answer with nothing but their
// refusal, so one sent again is stored once (SentWrite) and has nothing to
// answer a second time. A write that answers with a value, or refuses with
// what stands in its way, is named where that can cross.
func DatabaseWrites() []string {
	return []string{
		// a fleet's database
		"DoneQueued", "DropHostTimer", "DropNotes", "DropShown", "DropStart", "HandNotes", "HoldMessage",
		"HoldNote", "HoldQueued", "HoldStart", "PutAgentState", "PutAnchor", "PutAppLook", "PutBinding",
		"PutConfig", "PutGiven", "PutHolds", "PutHostTimer", "PutInstance", "PutLaunch", "PutNotice",
		"PutOrchestrator", "PutProbe", "PutQueued", "PutTimer", "PutWait", "RemoveWait", "SeeAgent",
		"ShowAgents",
		// the machine's
		"KeepJobRun", "PutEngineRun", "PutProject", "PutUpkeepSettings", "ReleaseRoom", "ShowSlots",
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
//	Stop(), Upgrade()
func DatabaseUpkeep() []string {
	return []string{"Backup", "Check", "Compact", "Export", "LastBackup", "Restore", "Stop", "Upgrade"}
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
