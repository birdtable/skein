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
package edges
