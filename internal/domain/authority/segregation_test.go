package authority

import (
	"testing"
)

// A party is who holds one side of an item: the agent and the role it
// holds it in.
type party struct{ Agent, Role string }

// A segregation is what a level's segregate list says of one item, built by
// one party and approved by another: allowed, or refused with the reason.
type segregation struct {
	Allowed bool
	Reason  string
}

// The reasons a segregation refuses an item.
const (
	sameAgent   = "same-agent"
	sameRole    = "same-role"
	roleOutside = "role-outside"
)

// segregators are what TestSegregation holds: the reference, which fixes
// the rule, and the code's own once it exists.
func segregators() map[string]func(segregate []string, build, approve party) segregation {
	return map[string]func(segregate []string, build, approve party) segregation{
		"reference": referenceSegregated,
		"Segregated": func(segregate []string, build, approve party) segregation {
			return segregation(Segregated(Level{Segregate: segregate}, Party{build.Agent, build.Role, true}, Party{approve.Agent, approve.Role, true}))
		},
	}
}

// referenceSegregated is ruling 46's segregation as plainly as it can be
// written, on one machine and with no server. segregate names two roles,
// the approving role first and the building role second, as a level writes
// segregate = [steward, builder]: an item is built by the second and
// approved by the first. The same agent on both sides is refused, whatever
// its roles; so is one role on both sides; and so is either side held in a
// role other than its own, so a steward may not take a builder's item. A
// level that names no segregation refuses nothing here.
func referenceSegregated(segregate []string, build, approve party) segregation {
	if len(segregate) != 2 {
		return segregation{Allowed: true}
	}
	switch {
	case build.Agent == approve.Agent:
		return segregation{Reason: sameAgent}
	case build.Role == approve.Role:
		return segregation{Reason: sameRole}
	case approve.Role != segregate[0] || build.Role != segregate[1]:
		return segregation{Reason: roleOutside}
	}
	return segregation{Allowed: true}
}

// #1881 (ruling 46): a level with segregate = [steward,
// builder] refuses the same agent, or the same role, holding both the build
// and the approval of one item, and a steward taking a builder's item; a
// different agent approving as steward an item a builder built passes. A
// level with no segregate list refuses none of them. The rule is held by a
// reference written here, and the code's segregation joins segregators when
// it lands, held to the same table.
//
// What it costs when this fails: one agent, or two agents in one role,
// build and approve the same change, and four eyes are two.
func TestSegregation(t *testing.T) {
	t.Parallel()
	pair := []string{"steward", "builder"}
	cases := []struct {
		name           string
		segregate      []string
		build, approve party
		want           segregation
	}{
		{"a steward approves a builder's item", pair, party{"ann", "builder"}, party{"bo", "steward"}, segregation{Allowed: true}},
		{"the same agent builds and approves", pair, party{"ann", "builder"}, party{"ann", "steward"}, segregation{Reason: sameAgent}},
		{"the same agent in one role", pair, party{"ann", "builder"}, party{"ann", "builder"}, segregation{Reason: sameAgent}},
		{"two builders, one approving", pair, party{"ann", "builder"}, party{"bo", "builder"}, segregation{Reason: sameRole}},
		{"two stewards, one building", pair, party{"ann", "steward"}, party{"bo", "steward"}, segregation{Reason: sameRole}},
		{"a steward takes a builder's item", pair, party{"ann", "steward"}, party{"bo", "builder"}, segregation{Reason: roleOutside}},
		{"a role the list does not name approves", pair, party{"ann", "builder"}, party{"bo", "hub"}, segregation{Reason: roleOutside}},
		{"no segregation, the same agent", nil, party{"ann", "builder"}, party{"ann", "builder"}, segregation{Allowed: true}},
	}
	for name, segregated := range segregators() {
		for _, c := range cases {
			if got := segregated(c.segregate, c.build, c.approve); got != c.want {
				t.Errorf("%s: %s: %+v, want %+v", name, c.name, got, c.want)
			}
		}
	}
}

// A role the roster does not know is unread, and a level that asks for four
// eyes refuses it on either side (R9); a level that asks for none compares
// no roles and refuses nothing.
//
// What it costs when this fails: an agent the roster cannot place approves
// an item as if it held the role it claims.
func TestSegregatedRefusesARoleTheRosterDoesNotKnow(t *testing.T) {
	t.Parallel()
	pair := Level{Segregate: []string{"steward", "builder"}}
	ann, bo := Party{"ann", "builder", true}, Party{"bo", "steward", true}
	unknownAnn, unknownBo := Party{"ann", "ghost", false}, Party{"bo", "ghost", false}
	for _, c := range []struct {
		name           string
		l              Level
		build, approve Party
		want           Segregation
	}{
		{"an unknown approving role", pair, ann, unknownBo, Segregation{Reason: RoleUnread}},
		{"an unknown building role", pair, unknownAnn, bo, Segregation{Reason: RoleUnread}},
		{"the same agent, its role unknown", pair, unknownAnn, Party{"ann", "steward", true}, Segregation{Reason: RoleUnread}},
		{"no segregation, an unknown role", Level{}, unknownAnn, unknownBo, Segregation{Allowed: true}},
		{"both known", pair, ann, bo, Segregation{Allowed: true}},
	} {
		if got := Segregated(c.l, c.build, c.approve); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
