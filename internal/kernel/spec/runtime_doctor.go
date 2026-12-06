package spec

// What fleet's commands and doctor ask of a runtime beyond its session list
// (#3158): a runtime of their own, and what a home's settings say, so cli/cmd
// imports no runtime (P12).

import "context"

// A RuntimeMaker makes the runtime a command drives: alive, homes and git are
// what its calls read, each nil for none.
type RuntimeMaker interface {
	Make(alive Liveness, homes []Home, git Git) Runtime
}

// A Setting is one line of doctor's report: the key, what it is in a home,
// and whether that is the runtime's default.
type Setting struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Default bool   `json:"default"`
}

// An Examiner is what doctor reads of a runtime.
type Examiner interface {
	// TestedVersions are the versions whose session list skein has read.
	TestedVersions() []string
	// HomeSettings are the settings of the home in dir as doctor prints
	// them, every default for a home with no settings file, and whether the
	// home turned continuing after a usage limit off (D23).
	HomeSettings(dir string) (report []Setting, noAutoContinue bool, err error)
	// Declared is the runtime's declaration of every capability, nil when it
	// declares none, which doctor reads as unread and never as every guard held.
	Declared() Caps
}

// Make makes a runtime whose every call fails with the stand-in's error.
func (m missingRuntime) Make(Liveness, []Home, Git) Runtime { return unmadeRuntime(m) }

// TestedVersions names none.
func (missingRuntime) TestedVersions() []string { return nil }

// Declared declares nothing.
func (missingRuntime) Declared() Caps { return nil }

// HomeSettings reads nothing and fails with the stand-in's error.
func (m missingRuntime) HomeSettings(string) ([]Setting, bool, error) { return nil, false, m.err }

// unmadeRuntime is the runtime nobody registered: it starts, stops and reads
// nothing, and says why.
type unmadeRuntime struct{ err error }

func (unmadeRuntime) Name() string                                          { return "" }
func (u unmadeRuntime) Detect(context.Context) (Info, error)                { return Info{}, u.err }
func (unmadeRuntime) Caps() CapabilitySet                                   { return nil }
func (u unmadeRuntime) Start(StartSpec) (Command, error)                    { return Command{}, u.err }
func (u unmadeRuntime) Resume(SessionRef, StartSpec) (Command, error)       { return Command{}, u.err }
func (u unmadeRuntime) StandDown(context.Context, SessionRef, string) error { return u.err }
func (u unmadeRuntime) Sessions(context.Context) ([]SessionRead, error)     { return nil, u.err }
