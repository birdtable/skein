package read

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
)

// A Companion is one level's .md file beside its TOML, as the brief carries
// it: where it is, and its contents' digest and size. A file that cannot be
// read is Unread, with no digest and no size, never an empty file (R5).
type Companion struct {
	Level string
	// Path is as config show prints it: skein.md, kinds/<kind>.md,
	// agents/<name>.md. File is where it is on disk.
	Path, File string
	Digest     string // sha256 of its contents, hex
	Bytes      int
	Unread     bool
}

// Companions reads each .md file f names, in f's order: skein.md, then
// each kind's, then each agent's.
func Companions(f Files) []Companion {
	out := make([]Companion, 0, len(f.MD))
	for _, path := range f.MD {
		c := Companion{Level: Project, Path: filepath.Base(path), File: path}
		switch dir := filepath.Base(filepath.Dir(path)); dir {
		case KindsDir:
			c.Level, c.Path = Kind, dir+"/"+c.Path
		case AgentsDir:
			c.Level, c.Path = Agent, dir+"/"+c.Path
		}
		b, err := readCapped(path)
		if err != nil {
			c.Unread = true
		} else {
			sum := sha256.Sum256(b)
			c.Digest, c.Bytes = hex.EncodeToString(sum[:]), len(b)
		}
		out = append(out, c)
	}
	return out
}
