package spec

// A runtime's plugin (#947, the plugin's writer in the runtime's adapter):
// the core says what the plugin holds, a PluginSpec, and the runtime writes
// it in its own format, so the core names no runtime's file (P12).

// A PluginSpec is what a runtime's plugin is built from, all of it the
// core's: the hook program every entry runs, an absolute path; the events it
// registers, in order; each entry's budget in seconds, by its event and the
// word after it ("" on a plain entry); the entries that wake a session idle
// at its prompt, by event, with the word of the second entry that does it,
// or "" where the event's own entry does; the guards that fail closed, by
// word, each with the tools it matches; the skills it carries, by name, each
// its text; and the hook contract it is built for.
type PluginSpec struct {
	Program  string
	Events   []string
	Budget   func(event, word string) int
	Rewake   map[string]string
	Closed   map[string]string
	Skills   map[string]string
	Contract int
}

// A PluginWriter is a runtime's plugin: its files for a spec, by path in the
// plugin's folder, those files written under a folder, where in a folder its
// hooks file is, and the program a hooks file runs.
type PluginWriter interface {
	PluginFiles(s PluginSpec) (map[string][]byte, error)
	WritePlugin(dir string, s PluginSpec) error
	HooksFile(dir string) string
	BinaryIn(hooksJSON []byte) (string, error)
}

// PluginFiles writes nothing and fails with the stand-in's error.
func (m missingRuntime) PluginFiles(PluginSpec) (map[string][]byte, error) { return nil, m.err }

// WritePlugin writes nothing and fails with the stand-in's error.
func (m missingRuntime) WritePlugin(string, PluginSpec) error { return m.err }

// HooksFile is no file.
func (missingRuntime) HooksFile(string) string { return "" }

// BinaryIn reads nothing and fails with the stand-in's error.
func (m missingRuntime) BinaryIn([]byte) (string, error) { return "", m.err }
