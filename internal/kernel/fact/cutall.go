package fact

import "slices"

// CutAll is f cut at each of ms, in one pass: len(ms)+1 parts, part i the
// facts of the lines from ms[i-1] up to ms[i], as Cut at each mark in turn
// would give them. A session goes with the first part, and a message with
// its action's. ms is sorted, ascending.
func (f Facts) CutAll(ms []int64) []Facts {
	out := make([]Facts, len(ms)+1)
	part := func(o int64) int {
		i, _ := slices.BinarySearch(ms, o+1)
		return i
	}
	out[0].Sessions = f.Sessions
	spread(out, f.Totals, func(v Total) int64 { return v.Offset }, part, func(p *Facts) *[]Total { return &p.Totals })
	spread(out, f.Prompts, func(v Prompt) int64 { return v.Offset }, part, func(p *Facts) *[]Prompt { return &p.Prompts })
	spread(out, f.Calls, func(v Call) int64 { return v.Offset }, part, func(p *Facts) *[]Call { return &p.Calls })
	spread(out, f.Actions, func(v Action) int64 { return v.Offset }, part, func(p *Facts) *[]Action { return &p.Actions })
	spread(out, f.Events, func(v Event) int64 { return v.Offset }, part, func(p *Facts) *[]Event { return &p.Events })
	spread(out, f.Compactions, func(v Compaction) int64 { return v.Offset }, part, func(p *Facts) *[]Compaction { return &p.Compactions })
	spread(out, f.Failures, func(v Failure) int64 { return v.Offset }, part, func(p *Facts) *[]Failure { return &p.Failures })
	spread(out, f.Work, func(v Work) int64 { return v.Offset }, part, func(p *Facts) *[]Work { return &p.Work })
	spread(out, f.Outcomes, func(v Outcome) int64 { return v.Offset }, part, func(p *Facts) *[]Outcome { return &p.Outcomes })
	spread(out, f.Commits, func(v Commit) int64 { return v.Offset }, part, func(p *Facts) *[]Commit { return &p.Commits })
	spread(out, f.PRs, func(v PR) int64 { return v.Offset }, part, func(p *Facts) *[]PR { return &p.PRs })
	spread(out, f.SkeinActions, func(v SkeinAction) int64 { return v.Offset }, part, func(p *Facts) *[]SkeinAction { return &p.SkeinActions })
	spread(out, f.Received, func(v Received) int64 { return v.Offset }, part, func(p *Facts) *[]Received { return &p.Received })
	spread(out, f.Backgrounds, func(v Background) int64 { return v.Offset }, part, func(p *Facts) *[]Background { return &p.Backgrounds })
	spread(out, f.Starts, func(v Start) int64 { return v.Offset }, part, func(p *Facts) *[]Start { return &p.Starts })
	spread(out, f.JobTakes, func(v JobTake) int64 { return v.Offset }, part, func(p *Facts) *[]JobTake { return &p.JobTakes })
	of := f.actionLines()
	for _, msg := range f.Messages {
		i := len(ms) // a message whose action is in no part goes with the last, as Cut's after
		if o, ok := of[msg.Action]; ok {
			i = part(o)
		}
		out[i].Messages = append(out[i].Messages, msg)
	}
	return out
}

// EachLine calls fn with each fact Lines names, by its line: what a cut at
// a line moves. A message goes with its action's line.
func (f Facts) EachLine(fn func(line int64, fact any)) {
	each(f.Totals, func(v Total) int64 { return v.Offset }, fn)
	each(f.Prompts, func(v Prompt) int64 { return v.Offset }, fn)
	each(f.Calls, func(v Call) int64 { return v.Offset }, fn)
	each(f.Actions, func(v Action) int64 { return v.Offset }, fn)
	each(f.Events, func(v Event) int64 { return v.Offset }, fn)
	each(f.Compactions, func(v Compaction) int64 { return v.Offset }, fn)
	each(f.Failures, func(v Failure) int64 { return v.Offset }, fn)
	each(f.Work, func(v Work) int64 { return v.Offset }, fn)
	each(f.Outcomes, func(v Outcome) int64 { return v.Offset }, fn)
	each(f.Commits, func(v Commit) int64 { return v.Offset }, fn)
	each(f.PRs, func(v PR) int64 { return v.Offset }, fn)
	each(f.SkeinActions, func(v SkeinAction) int64 { return v.Offset }, fn)
	each(f.Received, func(v Received) int64 { return v.Offset }, fn)
	each(f.Backgrounds, func(v Background) int64 { return v.Offset }, fn)
	each(f.Starts, func(v Start) int64 { return v.Offset }, fn)
	each(f.JobTakes, func(v JobTake) int64 { return v.Offset }, fn)
	of := f.actionLines()
	for _, msg := range f.Messages {
		if o, ok := of[msg.Action]; ok {
			fn(o, msg)
		}
	}
}

// actionLines is each action's line, by its id.
func (f Facts) actionLines() map[string]int64 {
	of := make(map[string]int64, len(f.Actions))
	for _, a := range f.Actions {
		of[a.ID] = a.Offset
	}
	return of
}

func spread[T any](out []Facts, s []T, at func(T) int64, part func(int64) int, field func(*Facts) *[]T) {
	for _, v := range s {
		p := field(&out[part(at(v))])
		*p = append(*p, v)
	}
}

func each[T any](s []T, at func(T) int64, fn func(int64, any)) {
	for _, v := range s {
		fn(at(v), v)
	}
}
