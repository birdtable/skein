package spec

import (
	"fmt"
	"io/fs"
	"sync"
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
	// Judge is Read's refusal of the file at path as it is now, nil where
	// Read would hand it over: the same walk of the names on its way and the
	// same open, with nothing read from it.
	Judge(path string) error
	// ForOneLoad is this reader for the files of one load: whom a file may
	// belong to is looked up at its first Read or Judge and held for the
	// rest, while each file and folder is judged at its own Read, as before.
	// It is let go with the load, so the next one looks again. A reader that
	// wraps another wraps what the other answers here.
	ForOneLoad() ConfigFiles
	// List is the names of the files in dir, a folder of config files such
	// as the kinds/ beside a roster, sorted, its folders left out.
	List(dir string) ([]string, error)
	// Derive is this machine's cap and floor, by the rule: what a
	// machine.toml with floors and no cap is held to.
	Derive(rule DeriveRule) Derived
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
