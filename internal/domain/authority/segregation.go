package authority

// A Party is who holds one side of an item, as the roster says: the agent,
// the role it holds it in, and whether the roster knows that role. A party
// the roster could not place is not Known, and its role is unread.
type Party struct {
	Agent, Role string
	Known       bool
}

// A Segregation is what a level's segregate list says of one item, built by
// one party and approved by another: allowed, or refused with the reason.
type Segregation struct {
	Allowed bool
	Reason  string
}

// The reasons Segregated refuses an item.
const (
	SameAgent   = "same-agent"   // one agent builds and approves
	SameRole    = "same-role"    // one role on both sides
	RoleOutside = "role-outside" // a side held in a role other than its own
	RoleUnread  = "unread"       // a role the roster does not know
)

// Segregated is ruling 46's four eyes, on one machine: l.Segregate names
// the approving role first and the building role second, as a level writes
// segregate = [steward, builder]. Four eyes is off by default, so a level
// that names no pair refuses nothing. One that does refuses a role the
// roster does not know, as unread (R9), then the same agent on both sides,
// one role on both sides, and either side held in a role other than its
// own.
func Segregated(l Level, build, approve Party) Segregation {
	if len(l.Segregate) != 2 {
		return Segregation{Allowed: true}
	}
	switch {
	case !build.Known || !approve.Known:
		return Segregation{Reason: RoleUnread}
	case build.Agent == approve.Agent:
		return Segregation{Reason: SameAgent}
	case build.Role == approve.Role:
		return Segregation{Reason: SameRole}
	case approve.Role != l.Segregate[0] || build.Role != l.Segregate[1]:
		return Segregation{Reason: RoleOutside}
	}
	return Segregation{Allowed: true}
}
