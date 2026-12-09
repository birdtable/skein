package cmd

import "context"

// rootCtx is the context of a read that no caller hands one: a loop's port
// method or a command's entry with none to give. Each read under it is
// bounded by its own wait (bound's), so nothing waits on it unbounded.
func rootCtx() context.Context {
	return context.Background() //nolint:forbidigo // go.concurrency.1: the root of a call with no context to take; each read under it bounds itself
}
