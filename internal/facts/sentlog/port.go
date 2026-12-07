package sentlog

import (
	"context"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Log is spec.SendLog on each agent's own file under Dirs.
type Log struct{ Dirs paths.Dirs }

// CountSend is Add on the sending agent's file.
func (l Log) CountSend(ctx context.Context, c spec.SendCount) (int, error) {
	binding, err := l.Dirs.Binding(c.Project, c.Agent)
	if err != nil {
		return 0, err
	}
	return Add(ctx, filepath.Join(filepath.Dir(binding), File), c.To, c.At, c.Window, c.Limit)
}
