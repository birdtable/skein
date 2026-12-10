// Package edges makes skein's outside communication visible: every
// call skein makes outside itself goes through an adapter, and app/edges
// wraps each adapter so that every call becomes a fact, one spool event of
// kind skein.edge.<adapter>.<op>.
//
// The Recorder is the one place a call is recorded: it times the call,
// takes the bytes that crossed from the callee, maps its error to an
// outcome and a reason code, redacts its target, and appends the event. A
// recorder is a hook that only records, so it fails open: a spool that
// cannot be written is logged and the call's own result is returned
// unchanged.
//
// With Every set (the binary sets a minute), a call that returns ok within
// Slow is counted in memory and appended as one sum event a kind and
// target, its data's count the calls and its duration their total, at each
// interval and at Flush as the program ends; an error, a refusal and a slow
// call stay one event each. A reader of the kinds adds the count, as
// MachineEventSums does.
package edges
