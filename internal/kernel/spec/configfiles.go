package spec

import (
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/keyclass"
)

// ConfigFiles reads the config files skein runs on: the roster's layers,
// machine.toml and the instruction files beside them, each of which names
// commands skein starts with the person's rights, so each is read only when
// no other account can write it or a folder on its way. It also hands over
// the starter kinds, which are built into the binary and are no file on
// disk. The roster's reader and its checks take it handed in, and the
// machine file's package fills it.
type ConfigFiles interface {
	StarterKinds
	KeyLines
	// Read is the file at path, no more than limit bytes, once no other
	// account can write it or a folder on its way. A file that is not
	// there matches fs.ErrNotExist, and one past limit is a *TooBig.
	Read(path string, limit int64) ([]byte, error)
	// List is the names of the files in dir, a folder of config files such
	// as the kinds/ beside a roster, sorted, its folders left out.
	List(dir string) ([]string, error)
	// Machine is machine.toml at path, read and its keys checked:
	// ErrNoMachineFile when it is not there.
	Machine(path string) (MachineFile, error)
	// Stat is what the file or folder at path is now, its contents unread:
	// what a kept tree is held to.
	Stat(path string) (fs.FileInfo, error)
}

// StarterKinds are the kinds built into skein's binary, so a small project
// needs no kinds/ folder: each starter's bytes, as kinds/<kind>.toml would
// hold them, read as a built-in Doc and never from disk.
type StarterKinds interface {
	// Starters are the starter kinds' names, in order.
	Starters() []string
	// Starter is the starter kind's file, false when name is not one.
	Starter(name string) ([]byte, bool)
}

// KeyLines is where a roster file's keys are, from one walk of its TOML,
// so config shows and checks the line that sets a key without reading the
// parser itself.
type KeyLines interface {
	// KeyLines maps each key's dotted path in src to the line that sets it.
	KeyLines(src []byte) map[string]int
	// TableLines counts src's lines of keys by the top-level table they sit
	// in.
	TableLines(src []byte) map[string]int
}

// MachineFile is machine.toml as the roster's own reads take it: what the
// config tree checks of it, its [clones] and its launcher. A reader of the
// rest of the file names the machine file's own type, which fills this.
type MachineFile interface {
	// MachineCap is [cap], nil when it is not set.
	MachineCap() *int
	// MachineClones is [clones]: each repo's main clone on this machine.
	MachineClones() map[string]string
	// MachineLauncher is [launcher]'s launcher of this machine, over the
	// roster's, "" where it names none.
	MachineLauncher() string
	// MachineUnknown is each key the file holds that skein does not know.
	MachineUnknown() []keyclass.Unknown
	// StatusTimeout is [git] status_timeout as written, the time it is
	// read as, and the longest a git status read takes.
	StatusTimeout() (said string, read, longest time.Duration)
	// FloorsFit is whether the floors it sets fit this machine, an error
	// saying which does not.
	FloorsFit() error
}

// TooBig is a config file that holds more than its cap: its size, as the
// read found it, so the line says by how much.
type TooBig struct {
	// Path is the file asked for.
	Path string
	// Size is the file's size, and Limit the cap it is over.
	Size, Limit int64
	// Err is the reader's own refusal.
	Err error
}

// Error is the line skein has always said of a file past its cap.
func (e *TooBig) Error() string {
	return fmt.Sprintf("%s: %d bytes, more than the %d a config file may hold", e.Path, e.Size, e.Limit)
}

// Unwrap is the reader's own refusal.
func (e *TooBig) Unwrap() error { return e.Err }

var (
	configFilesMu sync.Mutex  //nolint:gochecknoglobals // the build's one wiring seam, as Wired; each binary's init fills it
	configFiles   ConfigFiles //nolint:gochecknoglobals // the build's one wiring seam, as Wired; each binary's init fills it
)

// RegisterConfigFiles wires c as the build's config file reader and
// returns a function that puts back what was wired before, for a test's
// cleanup. A build wires once.
func RegisterConfigFiles(c ConfigFiles) (restore func()) {
	configFilesMu.Lock()
	defer configFilesMu.Unlock()
	prev := configFiles
	configFiles = c
	return func() {
		configFilesMu.Lock()
		defer configFilesMu.Unlock()
		configFiles = prev
	}
}

// WiredConfigFiles is the config file reader the build wired, or
// ErrNotRegistered naming it.
func WiredConfigFiles() (ConfigFiles, error) {
	configFilesMu.Lock()
	defer configFilesMu.Unlock()
	if configFiles == nil {
		return nil, fmt.Errorf("the config files' reader: %w", ErrNotRegistered)
	}
	return configFiles, nil
}
