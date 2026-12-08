package fact

// And is f's facts and then g's, each slice of its own: a file read in two
// stretches is the facts of both, in the order they were read.
func (f Facts) And(g Facts) Facts {
	return Facts{
		Sessions: join(f.Sessions, g.Sessions), Totals: join(f.Totals, g.Totals), Prompts: join(f.Prompts, g.Prompts),
		Calls: join(f.Calls, g.Calls), Actions: join(f.Actions, g.Actions), Messages: join(f.Messages, g.Messages),
		Events: join(f.Events, g.Events), Compactions: join(f.Compactions, g.Compactions), Failures: join(f.Failures, g.Failures),
		Work: join(f.Work, g.Work), Outcomes: join(f.Outcomes, g.Outcomes), Commits: join(f.Commits, g.Commits),
		PRs: join(f.PRs, g.PRs), SkeinActions: join(f.SkeinActions, g.SkeinActions), Received: join(f.Received, g.Received),
		Backgrounds: join(f.Backgrounds, g.Backgrounds), Starts: join(f.Starts, g.Starts), RunNows: join(f.RunNows, g.RunNows),
		JobTakes: join(f.JobTakes, g.JobTakes), ForgeCalls: join(f.ForgeCalls, g.ForgeCalls),
		Steps: join(f.Steps, g.Steps), Artifacts: join(f.Artifacts, g.Artifacts), Proofs: join(f.Proofs, g.Proofs),
		Decisions: join(f.Decisions, g.Decisions), Links: join(f.Links, g.Links), CostLines: join(f.CostLines, g.CostLines),
	}
}

// join is a and then b in a slice of its own, nil when both are empty.
func join[T any](a, b []T) []T {
	if len(a)+len(b) == 0 {
		return nil
	}
	return append(append(make([]T, 0, len(a)+len(b)), a...), b...)
}
