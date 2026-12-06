package authority

// Satisfied is whether check's party can give r the check it asks for on an
// item builder built. A requirement with no independent check takes anyone.
// One with it takes an agent other than the builder, whatever role either
// holds, and refuses a party with no agent or one the roster could not
// place (R9).
func (r Requirement) Satisfied(check, builder Party) bool {
	if !r.Checker {
		return true
	}
	if !check.Known || !builder.Known || check.Agent == "" || builder.Agent == "" {
		return false
	}
	return check.Agent != builder.Agent
}
