package spec

// The events' kinds, so the Orchestrator's watch and report read and record
// events through spec and import no facts/event (D1): its write is
// events_wired.go's SpoolAppend, which gives an event its id. facts/event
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
	// it wrote.
	SpoolForgeCall = "forge.call"
)

// A recorded question's guard.decision line: the ask guard's,
// decision GuardRecord, the question's text under KeyQuestion and its tool
// call under KeyUseID. The notice round tells its lead and the record from it, and
// the morning report pairs a question let through with its tool.after by
// the call.
const (
	GuardAskName = "ask"
	GuardRecord  = "record"
	GuardAllow   = "allow"
	KeyQuestion  = "question"
	// KeyCheck and the three after it are a finished CronCreate's one-shot,
	// its fire time in RFC 3339, and the id a finished CronDelete dropped.
	KeyCheck        = "check"
	KeyCheckAt      = "check_at"
	KeyCheckPrompt  = "check_prompt"
	KeyCheckDropped = "check_dropped"
	KeyUseID        = "use_id"
)

// The hook's records of a tool call the Engine did not answer in time.
// GuardEngine is the guard.decision line of one refused for want of it, its
// token (kernel/reasons) under KeyReasonCode and the hook's entry under
// KeyEntry. KeyAnsweredAlone marks every line of one the plain entry
// answered alone: how long the Engine was waited for, in milliseconds, with
// the token of why under KeyReasonCode. doctor counts both.
const (
	GuardEngine      = "engine"
	KeyReasonCode    = "reason_code"
	KeyEntry         = "entry"
	KeyAnsweredAlone = "answered_alone_ms"
)
