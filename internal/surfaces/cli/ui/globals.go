package ui

// Run is what the global flags asked of this run, where a line is drawn or a
// question asked, or where a read would start the Engine: --quiet, --no-input,
// --no-color, --dry-run and --json. The root sets it as a run starts, and
// nothing else does.
var Run struct{ Quiet, NoInput, NoColour, DryRun, JSON bool } //nolint:gochecknoglobals // one run's, as Ended is
