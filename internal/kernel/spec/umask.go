package spec

import "slices"

// narrowed are the words a command runs through so what it makes is its
// account's alone to write. A pane takes the umask of the server that hosts
// it, which skein may not have started, and 0002, a Debian login's, leaves its
// files group-writable; the command's own shell is the last place to set it.
// The symbolic form takes away write from the group and from others and gives
// nothing back, so a stricter umask stays.
func narrowed() []string { return []string{"sh", "-c", `umask g-w,o-w; exec "$@"`, "sh"} }

// Narrowed is argv started so that no file or folder it makes is writable by
// its group or by others. An empty argv stays empty.
func Narrowed(argv []string) []string {
	if len(argv) == 0 {
		return argv
	}
	return append(narrowed(), argv...)
}

// Unnarrowed is argv without the words Narrowed put in it, for a system whose
// folders carry no mode bits to keep.
func Unnarrowed(argv []string) []string {
	words := narrowed()
	for i := range argv {
		if len(argv)-i > len(words) && slices.Equal(argv[i:i+len(words)], words) {
			return slices.Concat(argv[:i], argv[i+len(words):])
		}
	}
	return argv
}
