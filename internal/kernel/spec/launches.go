package spec

import (
	"context"
	"time"
)

// A Launch is the session a start last launched for Agent of the fleet
// Project, at At: the one the agent's next start resumes.
type Launch struct {
	Project, Agent, Session string
	At                      time.Time
}

// An Instance is a throwaway a run made in the fleet Project: Name, of
// Kind, run by Parent (empty: the operator) for Team, its parent's, the
// share it counts against, given Task, at At.
type Instance struct {
	Project, Name, Kind, Parent, Team, Task string
	At                                      time.Time
}

// LaunchRows are what a fleet's starts and runs keep of what they launched.
// PutLaunch keeps l in place of its agent's row, and Launch reads an
// agent's, ok false where it has none; PutInstance and Instance are the
// same of an instance by its name. A row the record would not keep is
// ErrRefusedRow, and leaves nothing written.
type LaunchRows interface { //nolint:iface // port: the store implements it and the Host calls it, outside this package
	PutLaunch(ctx context.Context, l Launch) error
	Launch(ctx context.Context, project, agent string) (Launch, bool, error)
	PutInstance(ctx context.Context, in Instance) error
	Instance(ctx context.Context, project, name string) (Instance, bool, error)
}

// A fleet's LaunchRows on skein-engine's socket: POST EngineLaunchPutPath
// keeps an EngineLaunch and POST EngineLaunchReadPath answers the one an
// EngineLaunchAsk names, its Session empty where there is none;
// EngineInstancePutPath and EngineInstanceReadPath are the same of an
// EngineInstance, its Kind empty where there is none. Each opens the
// fleet's database by name, owned or not, and a row the record refuses is a
// 400.
const (
	EngineLaunchPutPath    = "/launch/put"
	EngineLaunchReadPath   = "/launch/read"
	EngineInstancePutPath  = "/instance/put"
	EngineInstanceReadPath = "/instance/read"
)

// EngineLaunch is a Launch on the socket.
type EngineLaunch struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Agent    string    `json:"agent"`
	Session  string    `json:"session"`
	At       time.Time `json:"at,omitzero"`
}

// EngineInstance is an Instance on the socket.
type EngineInstance struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Parent   string    `json:"parent,omitempty"`
	Team     string    `json:"team,omitempty"`
	Task     string    `json:"task,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

// EngineLaunchAsk names one row: of Name, an agent or an instance, of the
// fleet Project.
type EngineLaunchAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Name     string `json:"name"`
}

// InstanceLister is the rows that answer every instance of a fleet at once,
// where LaunchRows' Instance answers one. A list that cannot be read is an
// error, never an empty list.
type InstanceLister interface { //nolint:iface // port: the store implements it and the door and app/bound call it, outside this package
	Instances(ctx context.Context, project string) ([]Instance, error)
}

// LaunchLister is the rows that answer every agent's last launch at once,
// where LaunchRows' Launch answers one. A list that cannot be read is an
// error, never an empty list.
type LaunchLister interface { //nolint:iface // port: the store implements it and the Engine calls it, outside this package
	Launches(ctx context.Context, project string) ([]Launch, error)
}

// EngineInstanceListPath answers an EngineLaunchAsk of project (its Name
// empty) with an EngineInstances: every instance the fleet kept.
const EngineInstanceListPath = "/instance/list"

// EngineInstances is a fleet's instances on the socket.
type EngineInstances struct {
	Contract  int              `json:"contract"`
	Instances []EngineInstance `json:"instances"`
}

// LaunchOf is l on the socket, carrying the contract.
func LaunchOf(l Launch) EngineLaunch {
	return EngineLaunch{Contract: DoorVersion, Project: l.Project, Agent: l.Agent, Session: l.Session, At: l.At}
}

// Launch is the Launch m carries.
func (m EngineLaunch) Launch() Launch {
	return Launch{Project: m.Project, Agent: m.Agent, Session: m.Session, At: m.At}
}

// InstanceOf is in on the socket, carrying the contract.
func InstanceOf(in Instance) EngineInstance {
	return EngineInstance{Contract: DoorVersion, Project: in.Project, Name: in.Name, Kind: in.Kind, Parent: in.Parent,
		Team: in.Team, Task: in.Task, At: in.At}
}

// Instance is the Instance m carries.
func (m EngineInstance) Instance() Instance {
	return Instance{Project: m.Project, Name: m.Name, Kind: m.Kind, Parent: m.Parent, Team: m.Team, Task: m.Task, At: m.At}
}
