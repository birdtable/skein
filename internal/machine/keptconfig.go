package machine

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// configs is each machine.toml this process read, kept while the file and
// its folder stand: every command the Engine's worker serves reads it, some
// more than once, and each read walks its folders for their owners.
var configs struct { //nolint:gochecknoglobals // the process's memory of what it read, guarded by its mutex
	sync.Mutex
	by map[string]keptConfig
}

// keptConfig is a machine.toml read and checked, with the file and its
// folder as they were then.
type keptConfig struct {
	file, dir os.FileInfo
	c         Config
}

// settleConfig is how near a file's time may be to its read and what was
// read still be kept: a filesystem's clock may tick in whole seconds, so a
// second edit as soon could keep its size and its time.
const settleConfig = 2 * time.Second

// keptConfigAt is the Config read from path before, where st is the file as
// it was then and its folder reads as it did.
func keptConfigAt(path string, st os.FileInfo) (Config, bool) {
	configs.Lock()
	k, ok := configs.by[path]
	configs.Unlock()
	if !ok || !sameStat(k.file, st) {
		return Config{}, false
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil || !sameStat(k.dir, dir) {
		return Config{}, false
	}
	return k.c, true
}

// keepConfig keeps c, read from path as st found it at began, unless the
// file changed within settleConfig of the read.
func keepConfig(path string, st os.FileInfo, began time.Time, c Config) {
	dir, err := os.Stat(filepath.Dir(path))
	configs.Lock()
	defer configs.Unlock()
	if err != nil || !st.ModTime().Before(began.Add(-settleConfig)) {
		delete(configs.by, path)
		return
	}
	if configs.by == nil {
		configs.by = map[string]keptConfig{}
	}
	configs.by[path] = keptConfig{file: st, dir: dir, c: c}
}

// sameStat is whether a and b are one file, unchanged: its size, time and
// mode, an owner's change of mode included.
func sameStat(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode()
}
