package superset

import (
	"context"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Superset answers the launcher interface, and lists and retires too.
var (
	_ spec.Launcher  = (*Launcher)(nil)
	_ spec.AllLister = (*Launcher)(nil)
	_ spec.Retirer   = (*Launcher)(nil)
)

// recorder is a Runner that keeps every command and answers with out, or
// with what answer says for a command that starts with its key.
type recorder struct {
	ran    []string
	out    []byte
	err    error
	answer map[string]func() ([]byte, error)
}

func (r *recorder) run(_ context.Context, argv []string) ([]byte, error) {
	line := argvLine(argv)
	r.ran = append(r.ran, line)
	for prefix, f := range r.answer {
		if strings.HasPrefix(line, prefix) {
			return f()
		}
	}
	return r.out, r.err
}

var cmd = spec.Command{Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--", "Pick up your next ticket."},
	Dir: "/w/builder-2", Env: map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"}}
