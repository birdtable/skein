package engineclient

import (
	"crypto/rand"
	"net/http"
	"os"
	"strings"
	"sync/atomic"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// asking is a transport that names the command making each call, in
// spec.EngineAskerHeader, so the Engine can say who asks for what, and marks
// the Engine's own.
type asking struct {
	next http.RoundTripper
	who  string
}

func (a asking) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(spec.EngineAskerHeader, a.who)
	if n := named.Load(); n != nil {
		r.Header.Set(spec.EngineOwnHeader, n.mark)
	}
	return a.next.RoundTrip(r)
}

// ownName is the name the Engine gave its own process, and the mark each of
// its calls carries.
type ownName struct{ program, mark string }

// named is what NameSelf gave this process, nil for none.
var named atomic.Pointer[ownName] //nolint:gochecknoglobals // one name a process

// NameSelf has every call this process makes from now on name it program,
// whatever its file is called, and carry a mark made here. The Engine names
// itself, since a fleet's loop inside it calls its own door, which tells
// those calls from a caller's by the mark (OwnCall): taken for a caller's,
// they would keep the Engine from ever stopping by itself.
func NameSelf(program string) { named.Store(&ownName{program: program, mark: rand.Text()}) }

// OwnCall is whether a call with the headers h was made by this process,
// once it named itself: no other process has its mark, another Engine's
// among them.
func OwnCall(h http.Header) bool {
	n := named.Load()
	return n != nil && h.Get(spec.EngineOwnHeader) == n.mark
}

// self is how this process names itself to the Engine: the name it was given,
// else its command line's.
func self() string {
	if n := named.Load(); n != nil {
		return n.program
	}
	return askerName(os.Args)
}

// askerName is how a command line is named to the Engine: its program and
// its command's words, never a flag or an argument's value, since a command
// line is where text a person typed travels. "skein agent send", "skein hook
// claude pretooluse", "skein engine start".
func askerName(args []string) string {
	if len(args) == 0 {
		return ""
	}
	program := programs.Plain(args[0])
	var words []string
	for _, a := range args[1:] {
		if !word(a) {
			break
		}
		if words = append(words, strings.ToLower(a)); len(words) == mostWords {
			break
		}
	}
	switch command := names.Typed(words); {
	case len(words) == 0:
		return program
	case words[0] == names.Hook, words[0] == names.Engine, words[0] == names.Job:
		return program + " " + strings.Join(words, " ") // an event, a verb, a job's name: skein's own words
	case command != "":
		return program + " " + command // an agent's name comes after it
	}
	return program + " " + words[0]
}

// mostWords is how many of a command line's words name its caller.
const mostWords = 3

// word is whether a is a command's word: lower-case letters, digits, hyphens.
func word(a string) bool {
	for _, c := range a {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return a != "" && len(a) <= 24 && a[0] != '-'
}
