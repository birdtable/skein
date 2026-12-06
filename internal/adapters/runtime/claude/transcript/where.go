package transcript

import (
	"path/filepath"
	"strconv"
	"unicode/utf16"
)

// MaxDirName is the longest folder name Claude gives a working folder's
// transcripts before it cuts the name and adds a hash of the path.
const MaxDirName = 200

// Dir is the folder Claude keeps a working folder's transcripts in, under
// the config home configHome: the path with every character but a letter
// or a digit made a dash, and past MaxDirName, its first MaxDirName
// characters, a dash, and the path's hash in base 36 (Claude Code 2.1.305,
// read off a real folder of the third live trial).
func Dir(configHome, cwd string) string {
	b := []byte(cwd)
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			b[i] = '-'
		}
	}
	name := string(b)
	if len(name) > MaxDirName {
		name = name[:MaxDirName] + "-" + pathHash(cwd)
	}
	return filepath.Join(configHome, "projects", name)
}

// pathHash is Java's String.hashCode of p, over its UTF-16 code units, as
// a non-negative number in base 36: what JavaScript's simple string hash
// gives, which Claude uses for a long folder's name.
func pathHash(p string) string {
	var h int32
	for _, u := range utf16.Encode([]rune(p)) {
		h = 31*h + int32(u)
	}
	n := int64(h)
	if n < 0 {
		n = -n
	}
	return strconv.FormatInt(n, 36)
}

// Path is where Claude keeps session's transcript, for a session run in cwd
// under configHome.
func Path(configHome, cwd, session string) string {
	return filepath.Join(Dir(configHome, cwd), session+".jsonl")
}
