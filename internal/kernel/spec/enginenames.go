package spec

// The engine's names, which every program that starts, finds or packs it
// takes from here: the program, and its one unit per user as systemd and
// launchd name it.
const (
	EngineProgram     = "skein-engine"
	EngineSystemdUnit = EngineProgram + ".service"
	EngineLaunchAgent = "dev.skein.engine"
)
