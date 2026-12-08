package spec

import "time"

// A HookStart is one launched start whose lead is told, once, of each hook of
// its repo that cannot run for want of a program: the project, the agent, its
// lead, its folder, and the PATH its session will have, "" where the roster
// sets none, at Now.
type HookStart struct {
	Project, Agent, Lead, Dir, Path string
	Now                             time.Time
}
