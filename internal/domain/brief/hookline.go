package brief

// The hooks line (D25, #1796): what the agent's repo's git hooks need that
// its PATH lacks, as the caller read it, so the agent tells its lead rather
// than committing past the hook.

import "strings"

// hookLines writes a hooks line for each finding, in the order given.
func hookLines(findings []string, lead string, line func(k, v string)) {
	for _, f := range findings {
		line("hooks", hookLine(f, lead))
	}
}

// hookLine is one finding as the brief says it, with the one thing not to
// do about it and whom to tell: lead, or "your lead" when none is named.
func hookLine(finding, lead string) string {
	return strings.TrimSuffix(finding, ".") + ". Do not add --no-verify over it: tell " + lead + "."
}
