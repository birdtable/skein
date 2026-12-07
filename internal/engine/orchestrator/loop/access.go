package loop

import (
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// SignedIn blocks each start whose home the runtime is not signed in to,
// with the line doctor prints for that home, ahead of its folder's steps:
// a session started there would wait at the runtime's sign-in, which is a
// person's (R6). Each home is read once.
func (c *Crew) SignedIn(p *plan.Plan) {
	homes, signIn := map[string]spec.Home{}, c.Logins.SignIn()
	for _, h := range c.Homes {
		homes[h.Label] = h
	}
	for i, act := range p.Actions {
		if h, ok := homes[act.Home]; ok && act.Starts() {
			if line, id := signIn(h); line != "" {
				p.Actions[i].Do, p.Actions[i].Reason, p.Actions[i].Code, p.Actions[i].Dispatch, p.Actions[i].Finding = plan.Blocked, line, ending.Code(ending.NotReady), false, id
			}
		}
	}
}
