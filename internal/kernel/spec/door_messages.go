package spec

import "encoding/json"

// A DoorMessage is one call of skein-engine's socket, the door: its method
// and path, the message it takes (nil where it takes no body; a GET's query
// is its path's own) and the one it answers with on success. Also is the
// other answer a call gives while it waits, nil where it has none. Every
// refusal is an EngineRefusal. Each message's shape is pinned in
// testdata/door, and DoorVersion moves with them (door_numbers.txt).
type DoorMessage struct {
	Method, Path string
	Ask, Answer  any
	Also         any
}

// DoorLines is an answer that is not one JSON object but lines of them, as
// written: First, where it is not nil, then Each, one a line.
type DoorLines struct {
	First, Each any
}

// DoorPageBytes is the most the rows of one page of a list hold as the
// door answers them, unless its one row is larger: under the most a client
// reads of one answer, so a list longer than that comes back a page at a
// time, each page read after the last row of the one before.
const DoorPageBytes = 768 << 10

// DoorAppliedOne is the path of one Command's answer, by its id.
const DoorAppliedOne = EngineAppliedPath + "/{id}"

// DoorMessages is every call of the door, as the engine serves them and the
// client makes them.
func DoorMessages() []DoorMessage {
	const get, post = "GET", "POST"
	done := EngineDone{}
	return []DoorMessage{
		{Method: get, Path: EngineUpPath, Answer: EngineUp{}},
		{Method: get, Path: EngineFleetsPath, Answer: EngineFleets{}},
		{Method: get, Path: EngineOwnRunPath, Answer: EngineOwnRun{}},
		{Method: get, Path: EngineKeepingPath, Answer: EngineKeeping{}},
		{Method: get, Path: EngineToolWaitingPath, Answer: EngineToolWaiting{}},
		{Method: get, Path: EngineJobsPath, Answer: EngineJobs{}},
		{Method: post, Path: EngineOwnPath, Ask: EngineOwn{}, Answer: EngineFleets{}},
		{Method: post, Path: EngineLetGoPath, Ask: EngineLetGo{}, Answer: EngineFleets{}},
		{Method: post, Path: EngineAgentStatePath, Ask: EngineAgentState{}, Answer: done},
		{Method: post, Path: EngineSeenPath, Ask: EngineSeen{}, Answer: done},
		{Method: post, Path: EngineAgentRoundPath, Ask: EngineAgentRound{}, Answer: done},
		{Method: post, Path: EngineAgentsPath, Ask: EngineAgentsAsk{}, Answer: EngineAgents{}},
		{Method: post, Path: EngineOrchestratorPath, Ask: EngineOrchestrator{}, Answer: done},
		{Method: post, Path: EngineNoticeAddPath, Ask: EngineNotice{}, Answer: done},
		{Method: post, Path: EngineNoticePutPath, Ask: EngineNotice{}, Answer: done},
		{Method: post, Path: EngineNoticesPath, Ask: EngineNoticesAsk{}, Answer: EngineNotices{}},
		{Method: post, Path: EngineSentPath, Ask: EngineSent{}, Answer: EngineSentCount{}},
		{Method: post, Path: EngineWaitsPath, Ask: EngineWaitsAsk{}, Answer: EngineWaits{}},
		{Method: post, Path: EngineWaitPath, Ask: EngineWait{}, Answer: done},
		{Method: post, Path: EngineWaitDonePath, Ask: EngineWait{}, Answer: done},
		{Method: post, Path: EngineAppLookPath, Ask: EngineAppLook{}, Answer: done},
		{Method: post, Path: EngineAppLookedPath, Ask: EngineAppLookAsk{}, Answer: EngineAppLooked{}},
		{Method: post, Path: EngineShowAgentsPath, Ask: EngineShowAgents{}, Answer: done},
		{Method: post, Path: EngineAgentsShownPath, Ask: EngineAgentsShownAsk{}, Answer: EngineAgentsShown{}},
		{Method: post, Path: EngineDropShownPath, Ask: EngineDropShown{}, Answer: done},
		{Method: post, Path: EngineEventPath, Ask: EngineEvent{}, Answer: done},
		{Method: post, Path: EngineMachineEventsPath, Ask: EngineMachineEvents{}, Answer: done},
		{Method: post, Path: EngineEventsOfKindPath, Ask: EngineEventsAsk{}, Answer: EngineEventRows{}},
		{Method: post, Path: EngineLastHooksPath, Ask: LastHooksAsk{}, Answer: EngineLastHookRows{}},
		{Method: post, Path: EngineContextsPath, Ask: ContextsAsk{}, Answer: EngineContextRows{}},
		{Method: post, Path: EngineUsagePath, Ask: UsageAsk{}, Answer: EngineUsageRows{}},
		{Method: post, Path: EngineReportPath, Ask: ReportAsk{}, Answer: EngineReportRows{}},
		{Method: get, Path: EngineAnchorStatePath, Answer: EngineAnchorState{}},
		{Method: get, Path: EngineAnchorsPath, Answer: EngineAnchorList{}},
		{Method: post, Path: EngineAnchorPath, Ask: EngineAnchor{}, Answer: done},
		{Method: post, Path: EngineFactsHeldPath, Ask: EngineFactsAsk{}, Answer: EngineFactsHeld{}},
		{Method: post, Path: EngineFactsPutPath, Ask: EngineFactsPut{}, Answer: EngineFactsRound{}},
		{Method: post, Path: EngineQueueRowPath, Ask: EngineQueueRow{}, Answer: done},
		{Method: post, Path: EngineQueueOpenPath, Ask: EngineQueueAsk{}, Answer: EngineQueue{}},
		{Method: post, Path: EngineTimerPath, Ask: EngineTimer{}, Answer: done},
		{Method: post, Path: EngineGivenPath, Ask: EngineGiven{}, Answer: done},
		{Method: get, Path: EngineGivenPath, Answer: EngineGiven{}},
		{Method: post, Path: EngineLedgerPath, Ask: EngineLedgerLine{}, Answer: done},
		{Method: get, Path: EngineLedgerPath, Answer: DoorLines{Each: json.RawMessage{}}},
		{Method: post, Path: EngineExportPath, Ask: EngineExport{}, Answer: EngineExported{}},
		{Method: get, Path: EngineBackupPath, Answer: EngineBackedUp{}},
		{Method: post, Path: EngineBackupPath, Ask: EngineBackup{}, Answer: EngineBackedUp{}},
		{Method: get, Path: EngineLogPath, Answer: EngineLog{}},
		{Method: post, Path: EngineRestorePath, Ask: EngineRestore{}, Answer: EngineRestored{}},
		{Method: post, Path: EngineMessagePath, Ask: EngineMessage{}, Answer: EngineDelivered{}},
		{Method: post, Path: EngineInboxHoldPath, Ask: EngineNote{}, Answer: done},
		{Method: post, Path: EngineInboxHeldPath, Ask: EngineInboxAsk{}, Answer: EngineInbox{}},
		{Method: post, Path: EngineInboxFleetPath, Ask: EngineInboxAsk{}, Answer: EngineInbox{}},
		{Method: post, Path: EngineInboxHandPath, Ask: EngineInboxAsk{}, Answer: done},
		{Method: post, Path: EngineInboxDropPath, Ask: EngineInboxAsk{}, Answer: done},
		{Method: post, Path: EngineLaunchPutPath, Ask: EngineLaunch{}, Answer: done},
		{Method: post, Path: EngineLaunchReadPath, Ask: EngineLaunchAsk{}, Answer: EngineLaunch{}},
		{Method: post, Path: EngineInstancePutPath, Ask: EngineInstance{}, Answer: done},
		{Method: post, Path: EngineInstanceReadPath, Ask: EngineLaunchAsk{}, Answer: EngineInstance{}},
		{Method: post, Path: EngineInstanceListPath, Ask: EngineLaunchAsk{}, Answer: EngineInstances{}},
		{Method: post, Path: EngineBindingPutPath, Ask: EngineBinding{}, Answer: done},
		{Method: post, Path: EngineBindingReadPath, Ask: EngineLaunchAsk{}, Answer: EngineBinding{}},
		{Method: post, Path: EngineBindingListPath, Ask: EngineLaunchAsk{}, Answer: EngineBindings{}},
		{Method: post, Path: EngineBindingMovePath, Ask: EngineBindingMove{}, Answer: done},
		{Method: post, Path: EngineConfigPutPath, Ask: EngineConfig{}, Answer: done},
		{Method: post, Path: EngineConfigReadPath, Ask: EngineConfigAsk{}, Answer: EngineConfig{}},
		{Method: post, Path: EngineConfigMovePath, Ask: EngineBindingMove{}, Answer: done},
		{Method: post, Path: EngineReadingPutPath, Ask: EngineReadingPut{}, Answer: done},
		{Method: post, Path: EngineReadingReadPath, Ask: EngineLaunchAsk{}, Answer: EngineReading{}},
		{Method: post, Path: EngineHoldsReadPath, Ask: EngineHoldsAsk{}, Answer: EngineHolds{}},
		{Method: post, Path: EngineHoldsPutPath, Ask: EngineHoldsPut{}, Answer: done},
		{Method: post, Path: EngineHoldsReleasePath, Ask: EngineHoldsRelease{}, Answer: EngineReleased{}},
		{Method: get, Path: EngineStreamPath, Answer: DoorLines{First: EngineUp{}, Each: Moved{}}},
		{Method: post, Path: EngineHoldRoomPath, Ask: EngineHoldRoom{}, Answer: done},
		{Method: post, Path: EngineReleaseRoomPath, Ask: EngineReleaseRoom{}, Answer: done},
		{Method: post, Path: EngineRoomHeldPath, Ask: EngineRoomAsk{}, Answer: EngineRoom{}},
		{Method: post, Path: EngineDatabaseSizesPath, Ask: EngineSizesAsk{}, Answer: EngineSizes{}},
		{Method: get, Path: EngineDatabaseSchemasPath, Answer: EngineSchemas{}},
		{Method: post, Path: EngineApplyPath, Ask: EngineCommand{}, Answer: EngineQueued{}},
		{Method: get, Path: DoorAppliedOne, Answer: EngineApplied{}, Also: EngineQueued{}},
		{Method: post, Path: EngineAppliedPath, Ask: EngineApplied{}, Answer: EngineQueued{}},
		{Method: post, Path: EngineLandedPath, Ask: EngineLanded{}, Answer: EngineQueued{}},
		{Method: get, Path: EnginePendingPath, Answer: EngineCommand{}},
		{Method: post, Path: HookAskPath, Ask: HookAsk{}, Answer: HookAnswer{}},
		{Method: post, Path: EngineMachineEventSumsPath, Ask: EngineMachineEventSumsAsk{}, Answer: EngineEventSums{}},
		{Method: post, Path: EngineHoldStartPath, Ask: EngineHoldStart{}, Answer: done},
		{Method: post, Path: EngineDropStartPath, Ask: EngineDropStart{}, Answer: done},
		{Method: post, Path: EngineHoldQueuedPath, Ask: EngineHoldQueued{}, Answer: done},
		{Method: post, Path: EngineDoneQueuedPath, Ask: EngineDoneQueued{}, Answer: done},
		{Method: post, Path: EngineHeldStartsPath, Ask: EngineHeldStarts{}, Answer: EngineHeld{}},
		{Method: post, Path: EngineKeepJobRunPath, Ask: EngineKeepJobRun{}, Answer: done},
		{Method: post, Path: EngineJobRunsPath, Ask: EngineJobRunsAsk{}, Answer: EngineJobRuns{}},
		{Method: post, Path: EngineJobPeaksPath, Ask: EngineJobPeaksAsk{}, Answer: EngineJobPeaks{}},
		{Method: post, Path: EngineJobProofPath, Ask: EngineJobProofAsk{}, Answer: EngineJobProof{}},
		{Method: post, Path: EngineProjectsPath, Ask: EngineProjectsAsk{}, Answer: EngineProjects{}},
		{Method: post, Path: EnginePutProjectPath, Ask: EnginePutProject{}, Answer: done},
		{Method: post, Path: EngineForgetProjectPath, Ask: EngineForgetProject{}, Answer: EngineForgot{}},
	}
}
