package tmux

import (
	"context"
	"errors"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Finder = (*Launcher)(nil)

// Find is whether tmux is here, and the version tmux -V says.
func (t *Launcher) Find(ctx context.Context) spec.Found {
	out, err := t.Run(ctx, []string{tmuxProgram, "-V"})
	switch {
	case errors.Is(err, ErrNoTmux):
		return spec.Found{Name: tmuxProgram, Here: spec.No}
	case err != nil:
		return spec.Found{Name: tmuxProgram}
	}
	return spec.Found{Name: tmuxProgram, Here: spec.Yes, Version: versionIn(string(out))}
}

// versionIn is the first word of what tmux -V said that is a version, "" for
// none: tmux says "tmux 3.5a", and a Windows PC's "tmux v3.4.0".
func versionIn(said string) string {
	for w := range strings.FieldsSeq(said) {
		if v := strings.TrimPrefix(w, "v"); v != "" && v[0] >= '0' && v[0] <= '9' {
			return v
		}
	}
	return ""
}
