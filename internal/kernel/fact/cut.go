package fact

// Cut is f's facts from the lines before m, and the rest: what an index
// writes when it moves a file to m, and what it writes after. A session,
// which names no line, goes with the first part, and a message with its
// action, whose row it needs.
func (f Facts) Cut(m int64) (before, after Facts) {
	before.Sessions = f.Sessions
	before.Totals, after.Totals = cut(f.Totals, func(v Total) int64 { return v.Offset }, m)
	before.Prompts, after.Prompts = cut(f.Prompts, func(v Prompt) int64 { return v.Offset }, m)
	before.Calls, after.Calls = cut(f.Calls, func(v Call) int64 { return v.Offset }, m)
	before.Actions, after.Actions = cut(f.Actions, func(v Action) int64 { return v.Offset }, m)
	before.Events, after.Events = cut(f.Events, func(v Event) int64 { return v.Offset }, m)
	before.Compactions, after.Compactions = cut(f.Compactions, func(v Compaction) int64 { return v.Offset }, m)
	before.Failures, after.Failures = cut(f.Failures, func(v Failure) int64 { return v.Offset }, m)
	before.Work, after.Work = cut(f.Work, func(v Work) int64 { return v.Offset }, m)
	before.Outcomes, after.Outcomes = cut(f.Outcomes, func(v Outcome) int64 { return v.Offset }, m)
	before.Commits, after.Commits = cut(f.Commits, func(v Commit) int64 { return v.Offset }, m)
	before.PRs, after.PRs = cut(f.PRs, func(v PR) int64 { return v.Offset }, m)
	before.SkeinActions, after.SkeinActions = cut(f.SkeinActions, func(v SkeinAction) int64 { return v.Offset }, m)
	before.Received, after.Received = cut(f.Received, func(v Received) int64 { return v.Offset }, m)
	before.Backgrounds, after.Backgrounds = cut(f.Backgrounds, func(v Background) int64 { return v.Offset }, m)
	before.Starts, after.Starts = cut(f.Starts, func(v Start) int64 { return v.Offset }, m)
	before.JobTakes, after.JobTakes = cut(f.JobTakes, func(v JobTake) int64 { return v.Offset }, m)
	first := make(map[string]bool, len(before.Actions))
	for _, a := range before.Actions {
		first[a.ID] = true
	}
	for _, msg := range f.Messages {
		if first[msg.Action] {
			before.Messages = append(before.Messages, msg)
		} else {
			after.Messages = append(after.Messages, msg)
		}
	}
	return before, after
}

// Lines is every offset a fact names: where a file can be cut.
func (f Facts) Lines() []int64 {
	var out []int64
	add := func(o int64) { out = append(out, o) }
	for _, v := range f.Totals {
		add(v.Offset)
	}
	for _, v := range f.Prompts {
		add(v.Offset)
	}
	for _, v := range f.Calls {
		add(v.Offset)
	}
	for _, v := range f.Actions {
		add(v.Offset)
	}
	for _, v := range f.Events {
		add(v.Offset)
	}
	for _, v := range f.Compactions {
		add(v.Offset)
	}
	for _, v := range f.Failures {
		add(v.Offset)
	}
	for _, v := range f.Work {
		add(v.Offset)
	}
	for _, v := range f.Outcomes {
		add(v.Offset)
	}
	for _, v := range f.Commits {
		add(v.Offset)
	}
	for _, v := range f.PRs {
		add(v.Offset)
	}
	for _, v := range f.SkeinActions {
		add(v.Offset)
	}
	for _, v := range f.Received {
		add(v.Offset)
	}
	for _, v := range f.Backgrounds {
		add(v.Offset)
	}
	for _, v := range f.Starts {
		add(v.Offset)
	}
	for _, v := range f.JobTakes {
		add(v.Offset)
	}
	return out
}

func cut[T any](s []T, at func(T) int64, m int64) (before, after []T) {
	for _, v := range s {
		if at(v) < m {
			before = append(before, v)
		} else {
			after = append(after, v)
		}
	}
	return before, after
}
