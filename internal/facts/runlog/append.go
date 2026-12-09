package runlog

// The run log's one writer (#4694): a line appended to a day's log on the
// run repo's default branch, through the forge, by the fleet's worker. Each
// try reads the file at the branch's head commit, adds the line to what it
// just read and sends the file whole over that version; a file that moved
// meanwhile is read again and tried again, within the roster's bound. The
// write is then read back at the commit it made.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Entry is one line for a run log: the repo and its runs folder, the
// day's log in it, the line, and its commit's message.
type Entry struct {
	Repo, Runs, File, Text, Message string
}

// Append writes l.Text as the last line of l.File through forge, and is
// the commit that holds it. A file that moved is tried again up to retries
// more times; past that, and on any other refusal, the error says so.
func Append(ctx context.Context, forge spec.Forge, l Entry, retries int) (string, error) {
	switch {
	case strings.ContainsAny(l.Text, "\r\n"):
		return "", errors.New("a run-log line is one line: it holds a line break")
	case strings.TrimSpace(l.Text) == "":
		return "", errors.New("a run-log line says something: it is empty")
	}
	for try := 0; ; try++ {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("%s: %w", l.File, err)
		}
		at, err := forge.RunLog(ctx, l.Repo, l.File, "")
		if err != nil {
			return "", err
		}
		commit, err := forge.PutRunLog(ctx, spec.RunLogPut{Repo: l.Repo, Runs: l.Runs, File: l.File,
			Text: withLine(at.Text, l.Text), Over: at.Version, Message: l.Message})
		switch {
		case errors.Is(err, spec.ErrRunLogMoved) && try < retries:
			continue
		case errors.Is(err, spec.ErrRunLogMoved):
			return "", fmt.Errorf("%s in %s: %d tries, each met the file moved by another line first: %w", l.File, l.Repo, try+1, err)
		case err != nil:
			return "", err
		}
		return commit, readBack(ctx, forge, l, commit)
	}
}

// withLine is text with line added as its last line.
func withLine(text, line string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text + line + "\n"
}

// readBack is nil where l's line is in its file at commit, the commit the
// write made: read there, never at the branch, which can be served old.
func readBack(ctx context.Context, forge spec.Forge, l Entry, commit string) error {
	back, err := forge.RunLog(ctx, l.Repo, l.File, commit)
	if err != nil {
		return fmt.Errorf("%s in %s was written at %s and could not be read back: %w", l.File, l.Repo, commit, err)
	}
	for got := range strings.SplitSeq(back.Text, "\n") {
		if got == l.Text {
			return nil
		}
	}
	return fmt.Errorf("%s in %s was written at %s, and the line is not in it as read back", l.File, l.Repo, commit)
}
