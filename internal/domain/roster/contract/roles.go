// Package contract is what the roster promises the ports it feeds. Its
// first part is the role table: which roles an OS account holds on this
// machine, read from the project's configuration.
package contract

import "github.com/birdtable/skein/internal/kernel/spec"

// RolePerson is the role an account the table does not name holds: one
// person at their own machine.
const RolePerson spec.Role = "person"

// A RoleTable is the roles each OS account holds, by the account as the
// kernel names it: uid:<n> on Unix, the SID on Windows. An account it does
// not name holds RolePerson.
type RoleTable map[string][]spec.Role

// For is the roles the account holds: the table's, or RolePerson where it
// names none. The empty account is nobody's and holds none.
func (t RoleTable) For(account string) []spec.Role {
	if account == "" {
		return nil
	}
	if rs, ok := t[account]; ok && len(rs) > 0 {
		return append([]spec.Role(nil), rs...)
	}
	return []spec.Role{RolePerson}
}
