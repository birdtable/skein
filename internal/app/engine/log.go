package engine

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Log is the last spec.EngineLogLines lines of the Engine's log: asked of
// the Engine through logs, and read from its file through traces where it
// does not answer. It starts nothing. unread is why an Engine that is not
// simply down could not be asked (R9), nil otherwise, and err is the file's.
func Log(ctx context.Context, logs spec.EngineLogs, traces spec.EngineTraces) (lines []string, unread, err error) {
	answer, unread := logs.Log(ctx)
	if unread == nil {
		return answer.Lines, nil, nil
	}
	if errors.Is(unread, spec.ErrEngineDown) {
		unread = nil
	}
	lines, err = traces.LogTail(spec.EngineLogLines)
	return lines, unread, err
}
