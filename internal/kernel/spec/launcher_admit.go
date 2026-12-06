package spec

// EnvSettings are the variables the launchers read, which a watch must run
// with to reach what this one started: the tmux, its socket's folder, its
// timeout, and the superset.
var EnvSettings = []string{"SKEIN_TMUX", "SKEIN_TMUX_TIMEOUT", "TMUX_TMPDIR", "SKEIN_SUPERSET"}
