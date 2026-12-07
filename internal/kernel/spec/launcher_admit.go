package spec

// EnvSettings are the variables a watch or a worker must run with to see what
// its caller does: the tmux, its socket's folder, its timeout, the superset,
// and the account switcher's folder.
var EnvSettings = []string{"SKEIN_TMUX", "SKEIN_TMUX_TIMEOUT", "TMUX_TMPDIR", "SKEIN_SUPERSET", "SKEIN_CSWAP_DIR"} //nolint:gochecknoglobals // a fixed list
