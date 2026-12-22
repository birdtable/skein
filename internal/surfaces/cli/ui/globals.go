package ui

// Run is what the global flags asked of this run, where a line is drawn or a
// question asked: --quiet, --no-input and --no-color. The root sets it as a
// run starts, and nothing else does.
var Run struct{ Quiet, NoInput, NoColour bool } //nolint:gochecknoglobals // one run's, as Ended is
