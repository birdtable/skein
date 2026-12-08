package spec

// The spool's line kinds, so the Orchestrator's watch and report read and
// record the spool through spec and import no facts/spool (D1): its write
// is events_wired.go's SpoolAppend, which gives an event its id. facts/spool
// keeps its own names for each, which stay its callers' words.

// The kinds the spool's lines carry, among them a message received (the
// receiver's side of a message, kept so a notice needs no transcript), a
// queue's hold and admission, a resource sample and a notification sent.
const (
	SpoolSessionStart  = "session.start"
	SpoolSessionEnd    = "session.end"
	SpoolTurnStart     = "turn.start"
	SpoolTurnEnd       = "turn.end"
	SpoolTurnError     = "turn.error"
	SpoolToolBefore    = "tool.before"
	SpoolToolAfter     = "tool.after"
	SpoolToolFailed    = "tool.failed"
	SpoolAttention     = "attention"
	SpoolCompactBefore = "compact.before"
	SpoolCompactAfter  = "compact.after"
	SpoolSubagentStart = "subagent.start"
	SpoolSubagentEnd   = "subagent.end"
	SpoolMessageSent   = "message.sent"
	SpoolModelSwitch   = "model.switch"
	SpoolGuardDecision = "guard.decision"
	SpoolGuardUnread   = "guard.unread"
	// SpoolContractMismatch is an event a hook refused because its binary and the
	// launching skein disagree on the contract version.
	SpoolContractMismatch = "contract.mismatch"
	SpoolQueueHeld        = "queue.held"
	SpoolQueueAdmitted    = "queue.admitted"
	SpoolSample           = "sample"
	SpoolNotified         = "notified"
	SpoolNative           = "native"
	// SpoolForgeCall is a call an agent made of the forge's program through
	// skein's shim, src SrcForge, its data the API it reached and whether
	// it wrote (#3586).
	SpoolForgeCall = "forge.call"
)
