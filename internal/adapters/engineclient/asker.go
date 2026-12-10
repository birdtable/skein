package engineclient

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// asking is a transport that names the command making each call, in
// spec.EngineAskerHeader, so the Engine can say who asks for what.
type asking struct {
	next http.RoundTripper
	who  string
}

func (a asking) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(spec.EngineAskerHeader, a.who)
	return a.next.RoundTrip(r)
}

// askerName is how this process names itself to the Engine: its program and
// its command's words, never a flag or an argument's value, since a command
// line is where text a person typed travels. "skein status", "skein hook
// claude pretooluse", "skein engine worker".
func askerName(args []string) string {
	if len(args) == 0 {
		return ""
	}
	words := []string{strings.TrimSuffix(filepath.Base(args[0]), ".exe")}
	limit := 1 // a command's words after the program: one, three for those with subcommands
	for _, a := range args[1:] {
		if !word(a) {
			break
		}
		words = append(words, strings.ToLower(a))
		if len(words) == 2 && (a == "hook" || a == "engine" || a == "job") {
			limit = 3
		}
		if len(words)-1 >= limit {
			break
		}
	}
	return strings.Join(words, " ")
}

// word is whether a is a command's word: lower-case letters, digits, hyphens.
func word(a string) bool {
	for _, c := range a {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return a != "" && len(a) <= 24 && a[0] != '-'
}

// who is this process's name to the Engine.
var who = askerName(os.Args)
