package cmd

// The app's way into an agent's session: skein agent attach, run in the app's
// own process while the app has given up the terminal.

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// Enter is the run that takes the person at the terminal into agent's session.
func (h appHand) Enter(ctx context.Context, fleet, agent string) tui.ExecCommand {
	return &enter{open: func(took *bool) int {
		projects, err := h.s.projects() //nolint:contextcheck // the registry bounds its own wait on the Engine
		at := slices.IndexFunc(projects, func(p registry.Project) bool { return p.Name == fleet })
		if err != nil || at < 0 {
			con.Log("%s", con.Note(fleet+"'s skein.toml wasn't found"))
			return 1
		}
		return Open(ctx, OpenOptions{File: projects[at].File, Agent: agent, Took: took})
	}, in: os.Stdin}
}

// enter is one attach. Where it took nobody in, what it said stays on the
// screen until the person presses ↵, since the app draws over it.
type enter struct {
	open func(took *bool) int
	in   io.Reader
}

// Run attaches.
func (e *enter) Run() error {
	took := false
	code := e.open(&took)
	if took {
		return nil
	}
	con.Log("%s", con.Note("↵ goes back to skein."))
	_, err := bufio.NewReader(e.in).ReadString('\n')
	if code != 0 {
		return errors.New("you weren't taken into the session")
	}
	return err
}

// The streams are the process's own, which the attach reads and writes.
func (e *enter) SetStdin(io.Reader)  {}
func (e *enter) SetStdout(io.Writer) {}
func (e *enter) SetStderr(io.Writer) {}
