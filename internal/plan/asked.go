package plan

// Asked is what a queued start asked for, --fresh and --account, added to
// its line: it starts so when its room comes. "" for neither.
func (a Action) Asked() string {
	out := ""
	if a.Fresh {
		out = "; starts fresh: asked for with --fresh"
	}
	if a.AccountPin != "" {
		out += "; starts on " + a.AccountPin + ": asked for with --account"
	}
	return out
}
