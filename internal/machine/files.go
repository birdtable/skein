package machine

import (
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/starter"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// Files is the build's spec.ConfigFiles: the trusted reads of the OS
// reader, what this machine derives, and the starter kinds the binary
// carries. The roster's reader and its checks take it handed in, so
// they import none of them.
type Files struct {
	starter.Kinds
	tomllines.Reader
}

// Read is ReadTrusted.
func (Files) Read(path string, limit int64) ([]byte, error) { return ReadTrusted(path, limit) }

// List is ConfigFiles.
func (Files) List(dir string) ([]string, error) { return ConfigFiles(dir) }

// Derive is this machine's cap and floor, by the rule.
func (Files) Derive(rule spec.DeriveRule) spec.Derived { return Derive(rule) }

// Stat is os.Stat.
func (Files) Stat(path string) (fs.FileInfo, error) { return os.Stat(path) }

// Wire wires Files as the build's spec.ConfigFiles and this machine as its
// spec.JobMachine, and returns what puts back the ones wired before.
func Wire() func() {
	files, jobs := spec.RegisterConfigFiles(Files{}), spec.RegisterJobMachine(jobMachine{})
	return func() { files(); jobs() }
}
