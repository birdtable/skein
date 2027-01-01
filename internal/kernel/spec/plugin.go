package spec

import "strconv"

// A runtime's plugin (#947, the plugin's writer in the runtime's adapter):
// the core says what the plugin holds, a PluginSpec, and the runtime writes
// it in its own format, so the core names no runtime's file (P12).

// A PluginSpec is what a runtime's plugin is built from, all of it the
// core's: skein, by an absolute path, which every entry runs that Small
// does not; the small hook program's path, "" for none, which runs each entry
// Own does not name, being one only skein itself answers; the events it
// registers, in order; each entry's budget in seconds, by its event and the
// word after it ("" on a plain entry); the entries that wake a session idle
// at its prompt, by event, with the word of the second entry that does it,
// or "" where the event's own entry does; the guards that fail closed, by
// word, each with the tools it matches; the skills it carries, by name, each
// its text; and the hook contract it is built for.
type PluginSpec struct {
	Program  string
	Small    string
	Own      func(event, word string) bool
	Events   []string
	Budget   func(event, word string) int
	Rewake   map[string]string
	Closed   map[string]string
	Skills   map[string]string
	Contract int
	// HTTP, when not nil, has the runtime ask each tool call's question over
	// http itself, in place of running Program for it; every other entry
	// runs Program.
	HTTP *PluginHTTP
}

// A PluginHTTP is where a tool call's question is asked over http: URL, with
// the event and an entry's word after it, and the variable of the session's
// environment that holds its token, which the plugin names and never holds.
type PluginHTTP struct{ URL, TokenVar string }

// EnvHookToken is the variable a session's token for the Engine's http hook
// is in. It goes in the session's settings file and never in a launcher's
// environment, which is a command line other accounts can read.
const EnvHookToken = "SKEIN_HOOK_TOKEN" //nolint:gosec // the variable's name, not a token

// HookPortPath is the one path the Engine's http hook answers.
const HookPortPath = "/hook"

// HookPortURL is where a session asks the Engine's http hook at port.
func HookPortURL(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port) + HookPortPath
}

// A PluginWriter is a runtime's plugin: its files for a spec, by path in the
// plugin's folder, those files written under a folder, where in a folder its
// hooks file is, and the skein a hooks file runs.
type PluginWriter interface {
	PluginFiles(s PluginSpec) (map[string][]byte, error)
	WritePlugin(dir string, s PluginSpec) error
	HooksFile(dir string) string
	BinaryIn(hooksJSON []byte) (string, error)
	// AsksOverHTTP is nil where a session of the runtime at version, in the
	// config home home and the folder dir on system, a GOOS name, can ask
	// its tool calls over http and be refused where no answer comes, and
	// else why it can't.
	AsksOverHTTP(version, home, dir string) error
}

// AsksOverHTTP is never, with the stand-in's error.
func (m missingRuntime) AsksOverHTTP(string, string, string) error { return m.err }

// PluginFiles writes nothing and fails with the stand-in's error.
func (m missingRuntime) PluginFiles(PluginSpec) (map[string][]byte, error) { return nil, m.err }

// WritePlugin writes nothing and fails with the stand-in's error.
func (m missingRuntime) WritePlugin(string, PluginSpec) error { return m.err }

// HooksFile is no file.
func (missingRuntime) HooksFile(string) string { return "" }

// BinaryIn reads nothing and fails with the stand-in's error.
func (m missingRuntime) BinaryIn([]byte) (string, error) { return "", m.err }
