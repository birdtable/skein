package spec

// The engine's names, which every program that starts, finds or packs it
// takes from here: the program, which on Linux is its one unit per user's
// name too, and that unit's label on macOS. What a system adds to a unit's
// name is go-proc/service's to say.
const (
	EngineProgram     = "skein-engine"
	EngineLaunchAgent = "dev.skein.engine"
)
