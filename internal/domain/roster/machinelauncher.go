package roster

// TakeLauncher puts name, the launcher machine.toml gives this machine, over
// the one the roster's file names, which RosterLauncher then holds. An empty
// name leaves the file's, or puts it back.
func (f *Formation) TakeLauncher(name string) {
	if f.RosterLauncher != "" {
		f.Launcher, f.RosterLauncher = f.RosterLauncher, ""
	}
	if name != "" {
		f.Launcher, f.RosterLauncher = name, f.Launcher
	}
}
