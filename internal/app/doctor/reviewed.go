package doctor

// Reviewed change (#1983): a configuration version whose pull
// request no one but its author approved is a finding, one line an agent;
// a version whose reviews could not be read is said as unread, never as
// clean; and with no forge configured the check is off and says so. The
// check is handed in, app/changecontrol's report in doctor's own shape, as
// doctor --edges takes app/edges' links, so doctor imports no D9 package;
// nothing here reads the forge. Nothing wires it to a command.

import "strconv"

// ReviewedOff is what doctor says when no forge is configured.
const ReviewedOff = "reviewed change: off, no forge is configured"

// A ReviewedRow is one agent's configuration version that was not found
// reviewed, and why, in app/changecontrol's words.
type ReviewedRow struct {
	Agent, Version, Why string
}

// A ReviewedCheck is app/changecontrol's report: Off with no forge
// configured; else how many versions it checked, the ones no one but their
// author approved and the ones whose reviews or author were not read.
type ReviewedCheck struct {
	Off        bool
	Checked    int
	Unreviewed []ReviewedRow
	Unread     []ReviewedRow
}

// ReviewedLines are doctor's lines for c: ReviewedOff when it is off; a
// line for each agent whose version no one but its author approved, then
// one for each whose review was not read; and, when there is neither, one
// line saying how many were reviewed.
func ReviewedLines(c ReviewedCheck) []string {
	if c.Off {
		return []string{ReviewedOff}
	}
	out := []string{}
	for _, r := range c.Unreviewed {
		out = append(out, "reviewed change: "+r.Agent+"'s config "+r.Version+" is unreviewed: "+r.Why)
	}
	for _, r := range c.Unread {
		out = append(out, "reviewed change: "+r.Agent+"'s config "+r.Version+" is unread: "+r.Why)
	}
	switch n := c.Checked; {
	case len(out) > 0:
	case n == 0:
		out = append(out, "reviewed change: no agent's config to check")
	case n == 1:
		out = append(out, "reviewed change: 1 config, reviewed by someone other than its author")
	default:
		out = append(out, "reviewed change: "+strconv.Itoa(n)+" configs, each reviewed by someone other than its author")
	}
	return out
}
