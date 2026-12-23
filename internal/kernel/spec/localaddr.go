package spec

import "strings"

// pipePrefix starts every address go-socket's listen.Local gives for a named
// pipe, where a system has no socket's path to give.
const pipePrefix = `\\.\pipe\`

// IsPipe is whether addr, as go-socket's listen.Local gave it, is a named
// pipe's and not a socket's path. A pipe is no file: it has no folder to
// judge and no mode, and its access list and its owner guard it. The door,
// the approvals socket and the client each decide by this, never by the
// system's name.
func IsPipe(addr string) bool {
	return len(addr) > len(pipePrefix) && strings.EqualFold(addr[:len(pipePrefix)], pipePrefix)
}
