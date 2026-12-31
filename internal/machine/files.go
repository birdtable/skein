package machine

import (
	"io/fs"
	"os"

	osmachine "github.com/birdtable/skein/internal/adapters/machine"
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

// Judge is Read's refusal, by a lookup of its own.
func (Files) Judge(path string) error { return osmachine.NewTrustedLoad().Judge(path) }

// ForOneLoad is Files with one lookup of whom the load's files may belong to.
func (f Files) ForOneLoad() spec.ConfigFiles { return loadFiles{f, osmachine.NewTrustedLoad()} }

// loadFiles is Files for one load.
type loadFiles struct {
	Files
	load osmachine.TrustedLoad
}

// Read is ReadTrusted, by the load's one lookup.
func (l loadFiles) Read(path string, limit int64) ([]byte, error) { return l.load.Read(path, limit) }

// Judge is Read's refusal, by the load's one lookup.
func (l loadFiles) Judge(path string) error { return l.load.Judge(path) }

// ForOneLoad is l: its load is this one.
func (l loadFiles) ForOneLoad() spec.ConfigFiles { return l }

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
