package spec

// A runtime's config home, which the session list, trust and a start's
// environment name: the type lives here so the commands can name a
// home without importing the runtime that reads it.

// ConfigDirVar is the variable that names Claude's config home, the one
// runtime today: Env sets it for a start in a home other than the default.
const ConfigDirVar = "CLAUDE_CONFIG_DIR"

// PluginDirsVar names plugin folders Claude loads beside those on its command
// line. A host that adds its own there, as Orca does, would hand every agent a
// plugin the roster does not name, so its launcher clears it.
const PluginDirsVar = "CLAUDE_CODE_PLUGIN_DIRS"

// EnvPrefix begins every variable of skein's own.
const EnvPrefix = "SKEIN_"

// A Home is one config home: the folder ConfigDirVar names, with everything
// the runtime keeps per account under it ("All settings, session history,
// and plugins are stored under this path", Claude's env-vars docs, read
// 2026-10-20). Default is the home the runtime uses with the variable
// unset, so a call in it runs with it unset, as cswap's own wrapper does.
type Home struct {
	Label   string
	Dir     string
	Default bool
}

// ConfigDir is what ConfigDirVar is set to for a call in h: "" for the
// default home, which runs with it unset.
func (h Home) ConfigDir() string {
	if h.Default {
		return ""
	}
	return h.Dir
}
