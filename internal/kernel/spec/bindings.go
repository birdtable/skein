package spec

import (
	"context"
	"strconv"
)

// BindingRows are a fleet's bindings, which session each agent is, kept in
// its database. PutBinding keeps b in place of its agent's row; Binding
// reads an agent's, ErrNoBinding where it has none, and any other error is
// unread, never no binding; MoveBinding gives the row of agent from to agent
// to, nothing to do where from has none, and refused where to has one. A row
// the record would not keep is ErrRefusedRow, and leaves nothing written.
type BindingRows interface { //nolint:iface // port: the store implements it and the door and app/bound call it, outside this package
	PutBinding(ctx context.Context, b Binding) error
	Binding(ctx context.Context, project, agent string) (Binding, error)
	MoveBinding(ctx context.Context, project, from, to string) error
}

// A fleet's BindingRows on skein-engine's socket: POST EngineBindingPutPath
// keeps an EngineBinding, POST EngineBindingReadPath answers the one an
// EngineLaunchAsk names, Found false where there is none, and POST
// EngineBindingMovePath moves one as an EngineBindingMove says. Each opens
// the fleet's database by name, owned or not, and a row the record refuses
// is a 400.
const (
	EngineBindingPutPath  = "/binding/put"
	EngineBindingReadPath = "/binding/read"
	EngineBindingMovePath = "/binding/move"
)

// EngineBinding is a Binding on the socket: Found is false in a read's
// answer where the agent has none.
type EngineBinding struct {
	Contract int     `json:"contract"`
	Found    bool    `json:"found,omitempty"`
	Binding  Binding `json:"binding"`
}

// BindingLister is the rows that answer every binding of a fleet at once,
// where Binding answers one: BindingRows' implementations, and a program's
// way to a fleet's read in one call. A list that cannot be read is an error,
// every agent's binding unread, never an empty list.
type BindingLister interface { //nolint:iface // port: the store implements it and the door and app/bound call it, outside this package
	Bindings(ctx context.Context, project string) ([]Binding, error)
}

// EngineBindingListPath answers an EngineLaunchAsk of project (its Name
// empty) with an EngineBindings: every binding of the fleet, none where it
// has no database.
const EngineBindingListPath = "/binding/list"

// EngineBindings is a fleet's bindings on the socket.
type EngineBindings struct {
	Contract int       `json:"contract"`
	Bindings []Binding `json:"bindings"`
}

// EngineBindingMove asks that agent From's binding of the fleet Project be
// To's.
type EngineBindingMove struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	From     string `json:"from"`
	To       string `json:"to"`
}

// StepID is the id of a session's nth step: the session id and the count,
// so two sessions never share one and a resumed session goes on counting.
func StepID(session string, n int) string { return session + ":" + strconv.Itoa(n) }

// BindingOf is b on the socket, carrying the contract.
func BindingOf(b Binding) EngineBinding {
	return EngineBinding{Contract: DoorVersion, Found: true, Binding: b}
}
