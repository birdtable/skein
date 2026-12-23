package engine

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Tail is what engine logs prints: the log's last lines, and the notes a
// person reads after them.
type Tail struct {
	Lines []string
	Notes []string
}

// Log is the last spec.EngineLogLines lines of the Engine's log: asked of
// the Engine through logs, and read from its file through traces where it
// does not answer. It starts nothing. Its notes say why an Engine that is
// not simply down could not be asked (R9), and name the panic file where
// it holds anything, a crash's trace among what the process printed
// outside its day log. err is the log file's.
func Log(ctx context.Context, logs spec.EngineLogs, traces spec.EngineTraces) (Tail, error) {
	var t Tail
	answer, unread := logs.Log(ctx)
	var err error
	if unread == nil {
		t.Lines = answer.Lines
	} else {
		if !errors.Is(unread, spec.ErrEngineDown) {
			t.Notes = append(t.Notes, "not read: the Engine: "+unread.Error()+"; this is its log's file")
		}
		t.Lines, err = traces.LogTail(spec.EngineLogLines)
	}
	switch panics, perr := traces.Panics(); {
	case perr != nil:
		t.Notes = append(t.Notes, "not read: the Engine's panic file: "+perr.Error())
	case panics != "":
		t.Notes = append(t.Notes, "the Engine printed outside its log, as a crash's trace, in "+panics)
	}
	return t, err
}
