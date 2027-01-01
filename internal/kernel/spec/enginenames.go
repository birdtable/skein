package spec

// The engine's names, which every program that starts, finds or packs it
// takes from here: the program, which on Linux is its one unit per user's
// name too, and that unit's label on macOS. What a system adds to a unit's
// name is go-proc/service's to say.
const (
	EngineProgram     = "skein-engine"
	EngineLaunchAgent = "dev.skein.engine"
)

// HookProgram is the small hook program: what an agent's session runs for
// each event the Engine answers, in place of the whole of skein.
const HookProgram = "skein-hook"

// What a person is told the three are called: prose says these, and a command,
// a file or a path to type says the program's name.
const (
	EngineTitle   = "Skein Engine"
	DatabaseTitle = "Skein Database"
	HookTitle     = "Skein Hook"
)
