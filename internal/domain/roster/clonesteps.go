package formation

import "fmt"

// CloneSteps are a person's steps for repo's clone when it is not there yet:
// a clone of theirs that suggest finds, to name in machine.toml's [clones],
// unless the roster's machine already names one; and trust, the step that
// trusts the clone once, only where trust_folders is off, since a start
// otherwise marks its folders trusted itself (R6). suggest is called only
// when its answer is used, as it asks git.
func (f *Formation) CloneSteps(repo, trust string, suggest func() []string) []string {
	var steps []string
	if _, named := f.Clones[repo]; !named {
		for _, c := range suggest() {
			steps = append(steps, fmt.Sprintf("suggested: your clone %s is %s; to hang its worktrees off it and clone nothing, add to machine.toml's [clones]: %q = %q", c, repo, repo, c))
		}
	}
	if !f.Trusts() {
		steps = append(steps, trust)
	}
	return steps
}
