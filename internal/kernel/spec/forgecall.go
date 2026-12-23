package spec

import (
	"context"
	"time"
)

// The APIs a forge call reaches: its REST API or its GraphQL API, which a
// forge meters apart, each with a quota of its own an hour.
const (
	ForgeREST    = "rest"
	ForgeGraphQL = "graphql"
)

// A ForgeCall is what an agent's call of the forge's program asks, in
// skein's words: the adapter that knows the program's arguments says it,
// so nothing above it reads them.
type ForgeCall struct {
	// API is ForgeREST or ForgeGraphQL: the one the call mostly reaches.
	API string
	// Write is a call that changes something: a method other than GET, a
	// field or an input.
	Write bool
	// Create is a write that makes something people see, a comment, an issue, a
	// pull request: the forge limits those for a login apart from its hour's calls.
	Create bool
	// Once is a create that one request makes, so a refusal of it means that nothing
	// was made and the same call can be sent again; false wherever that is not plain.
	// Stdin is one of those whose text is read from stdin.
	Once, Stdin bool
	// Watch is a call that asks the forge again and again until something
	// changes: a watch, or an interval.
	Watch bool
	// Local is a call that asks the forge nothing: the program answers it
	// from the machine alone, so it is never counted or refused.
	Local bool
}

// A ForgeTry is one run of a create: its exit status, what it wrote, and whether the
// forge refused it for a limit of the login's.
type ForgeTry struct {
	Code     int
	Out, Err []byte
	Refused  bool
}

// A ForgeCLI is the forge's own program as an agent runs it, through
// skein's shim on the agent's PATH: Of says what a call asks, and
// Run runs the real program with the agent's arguments, in this process's
// streams, folder and environment.
type ForgeCLI interface {
	// Of is what args, the program's arguments, ask.
	Of(args []string) ForgeCall
	// Run runs the real program, the one past the shim on the PATH, with
	// args, and is its exit status.
	Run(ctx context.Context, args []string) (int, error)
	// Try runs the real program as Run does, a call that is Once, for at most
	// limit, with in as its stdin, nil for none, and keeps what it writes.
	Try(ctx context.Context, args []string, in []byte, limit time.Duration) (ForgeTry, error)
	// Cached is args with the program asked to keep the answer for ttl and
	// read it from there while it is fresh, where args are a read it can
	// keep; args as they are otherwise, or where they ask for a cache of
	// their own.
	Cached(args []string, ttl time.Duration) []string
	// Link puts the shim in dir, made where it is missing: a link named for
	// the program, to this binary, so dir first on a PATH runs the shim.
	Link(dir string) error
}

// SetForgeCLI wires c as the build's forge program and returns a function
// that puts back what was wired before.
func (l *Launchers) SetForgeCLI(c ForgeCLI) (restore func()) { return wire(l, &l.forgeCLI, c) }

// ForgeCLI is the build's forge program, nil where it wired none.
func (l *Launchers) ForgeCLI() ForgeCLI {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.forgeCLI
}
