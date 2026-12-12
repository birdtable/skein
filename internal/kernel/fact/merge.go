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

// Append adds g's facts after f's, into f's own slices: a feeder that
// gathers one file's facts across many reads grows them as append does,
// where And would copy every fact gathered so far each time. Only the owner
// of f's slices calls it; g's are copied, never kept.
func (f *Facts) Append(g Facts) {
	f.Sessions, f.Totals, f.Prompts = append(f.Sessions, g.Sessions...), append(f.Totals, g.Totals...), append(f.Prompts, g.Prompts...)
	f.Calls, f.Actions, f.Messages = append(f.Calls, g.Calls...), append(f.Actions, g.Actions...), append(f.Messages, g.Messages...)
	f.Events, f.Compactions, f.Failures = append(f.Events, g.Events...), append(f.Compactions, g.Compactions...), append(f.Failures, g.Failures...)
	f.Work, f.Outcomes, f.Commits = append(f.Work, g.Work...), append(f.Outcomes, g.Outcomes...), append(f.Commits, g.Commits...)
	f.PRs, f.SkeinActions, f.Received = append(f.PRs, g.PRs...), append(f.SkeinActions, g.SkeinActions...), append(f.Received, g.Received...)
	f.Backgrounds, f.Starts, f.RunNows = append(f.Backgrounds, g.Backgrounds...), append(f.Starts, g.Starts...), append(f.RunNows, g.RunNows...)
	f.JobTakes, f.ForgeCalls = append(f.JobTakes, g.JobTakes...), append(f.ForgeCalls, g.ForgeCalls...)
	f.Steps, f.Artifacts, f.Proofs = append(f.Steps, g.Steps...), append(f.Artifacts, g.Artifacts...), append(f.Proofs, g.Proofs...)
	f.Decisions, f.Links, f.CostLines = append(f.Decisions, g.Decisions...), append(f.Links, g.Links...), append(f.CostLines, g.CostLines...)
}

// Len is how many facts f holds, of every kind.
func (f Facts) Len() int {
	return len(f.Sessions) + len(f.Totals) + len(f.Prompts) + len(f.Calls) + len(f.Actions) + len(f.Messages) + len(f.Events) +
		len(f.Compactions) + len(f.Failures) + len(f.Work) + len(f.Outcomes) + len(f.Commits) + len(f.PRs) + len(f.SkeinActions) +
		len(f.Received) + len(f.Backgrounds) + len(f.Starts) + len(f.RunNows) + len(f.JobTakes) + len(f.ForgeCalls) +
		len(f.Steps) + len(f.Artifacts) + len(f.Proofs) + len(f.Decisions) + len(f.Links) + len(f.CostLines)
}
