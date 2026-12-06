// Package fixtures is the one set of made-up projects every config test
// reads (ruling 83): acme, a fleet of four agents with its teams, phases,
// run logs, kinds, agents' files, their md companions and a machine.toml,
// and tidy, a roster of two in the older [[agent]] form. The files are
// here, beside this file, so a test in any package reads the same set.
package fixtures

import (
	"path/filepath"
	"runtime"
)

// dir is this file's folder, where the projects are.
func dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(file)
}

// Project is the folder of the made-up project name: acme or tidy.
func Project(name string) string { return filepath.Join(dir(), name) }

// Roster is name's skein.toml.
func Roster(name string) string { return filepath.Join(Project(name), "skein.toml") }

// ConfigHome is acme's XDG_CONFIG_HOME: its skein/machine.toml is the
// machine the project runs on.
func ConfigHome() string { return filepath.Join(Project("acme"), "xdg") }

// Machine is acme's machine.toml.
func Machine() string { return filepath.Join(ConfigHome(), "skein", "machine.toml") }
