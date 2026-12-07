package read

import "sync"

// SessionOwners is whose each session the view has listed is: the project
// and the agent whose folder holds its transcript, so a fleet's record
// takes the file as its own. A session the view has not listed is not
// known yet.
type SessionOwners struct {
	mu sync.Mutex
	of map[string][2]string
}

// NewSessionOwners is an empty SessionOwners.
func NewSessionOwners() *SessionOwners { return &SessionOwners{of: map[string][2]string{}} }

// note says session is project's agent's.
func (o *SessionOwners) note(session, project, agent string) {
	if o == nil || session == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.of[session] = [2]string{project, agent}
}

// Resolve is the project and the agent of session, false where the view
// has not listed it.
func (o *SessionOwners) Resolve(session string) (project, agent string, known bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	w, ok := o.of[session]
	return w[0], w[1], ok
}
