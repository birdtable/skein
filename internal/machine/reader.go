package machine

// The machine as the operating system says it is the OS reader's, in
// internal/adapters/machine. These names
// forward to it, so a package that reads the machine keeps the import its
// layer baseline holds (as runtime/claude forwards its records reader).

import (
	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Info is the machine now, as the OS reader reads it.
type Info = osmachine.Info

// Read is the machine now.
func Read(state string) Info { return osmachine.Read(state) }

// PressureLevel is a pressure word as a number, mildest 0, -1 for a word
// that is neither scale's: the OS reader's.
func PressureLevel(s string) int { return osmachine.PressureLevel(s) }

// Derive is this machine's cap and floor, by the rule: the OS reader's.
func Derive(rule spec.DeriveRule) spec.Derived { return osmachine.Derive(rule) }

// Untrusted is a config file another account can write, or that sits in a
// folder another account can write: the OS reader's.
type Untrusted = osmachine.Untrusted

// TooBig is a config file past its cap, with its size.
type TooBig = osmachine.TooBig

// ConfigFiles is the names of the files in a folder of config files, its
// folders left out: the OS reader's.
func ConfigFiles(dir string) ([]string, error) { return osmachine.ConfigFiles(dir) }

// ReadTrusted reads a config file skein runs on, the roster's layers,
// machine.toml and their instruction files, no more than limit bytes, only
// when no other account can write it or a folder on its way: the one
// check every config read calls.
func ReadTrusted(path string, limit int64) ([]byte, error) {
	return osmachine.ReadTrusted(path, limit)
}
