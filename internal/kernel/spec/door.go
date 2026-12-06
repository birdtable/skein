package spec

import "context"

// A Door is how skein reaches a session on another machine: one wrapped
// call to a remote adapter, in skein's words. A remote adapter satisfies
// it and the wrapper that guards remote calls names it.
type Door interface {
	// Launch hosts the command on the far side and returns the handle it
	// gave the session.
	Launch(ctx context.Context, cmd Command) (handle string, err error)
	// State is what the far side reports of the session a handle names.
	// One that could not be read is an Observation with no state, never
	// idle.
	State(ctx context.Context, handle string) (Observation, error)
	// Events are the hook events the session raised, oldest first, from
	// after the event named by cursor ("" for all of them, as the far
	// side holds them), and the cursor to ask from next.
	Events(ctx context.Context, handle, cursor string) (events []Event, next string, err error)
}
