package tmux

// The one call that may start the psmux server, tmux new-session, run detached
// and broken out of every job the caller is in. The server owns every pane, so
// once it is outside the Engine's worker's job (go-proc Cmd.AllowBreakaway on
// the worker, Detached.AllowBreakaway on the Engine), the sessions it hosts
// outlive the worker's call and skein down on Windows (#615). The short query
// and kill calls stay on os/exec (run.go): they are waited on and read.
//
// Off Windows Breakaway changes nothing and tmux daemonises the server itself,
// so this is the one code path on every system (go-proc Detached docs).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/step"
)

// noWarmPool keeps a psmux server from holding spare shells and a standby
// server, which skein's sessions never use: psmux 3.4.0 keeps three idle
// shells a server, and each session is a server of its own. tmux reads no
// such variable.
const noWarmPool = "PSMUX_NO_WARM"

// startServer runs a tmux new-session as a detached tree of its own, with argv
// (less the words Exec stripped), in the environment and folder ctx carries less
// unset and with noWarmPool set, and waits for the client to exit, under limit.
// It reads the client's status and output as run does: a non-zero exit is an *ExitError carrying its status and
// stderr, output past maxOut is refused, and a client that never exits is cut
// off at limit. The psmux server the client forks is in the detached tree, not
// the caller's job, so it is not reaped with the client.
func startServer(ctx context.Context, path string, argv, unset []string, limit time.Duration, maxOut int) ([]byte, error) {
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// The client's stdout and stderr go to a file: a detached tree reads nothing
	// and writes to a file, never a pipe this process holds. The server tmux
	// forks detaches its own stdio, so it does not keep this file open.
	dir, err := os.MkdirTemp("", "skein-tmux-new-session-")
	if err != nil {
		return nil, fmt.Errorf("%q: a folder for tmux's output: %w", argv, err)
	}
	defer os.RemoveAll(dir)                                                              //nolint:errcheck // a temp folder the server does not hold once it has detached
	capture, err := os.OpenFile(filepath.Join(dir, "out"), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: a file in a temp folder this call just made, named by no one else
	if err != nil {
		return nil, fmt.Errorf("%q: a file for tmux's output: %w", argv, err)
	}
	defer capture.Close() //nolint:errcheck // closed again is no error worth telling

	runcost.Started(runcost.Name("tmux", argv[1:]...))
	defer runcost.Trace("tmux " + strings.Join(argv[1:min(len(argv), 3)], " "))()

	tree, err := startBrokenAway(proc.Start, serverTree(path, argv[1:], e.Dir(), serverEnv(e, unset), capture))
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	if tree.Leader == nil {
		return nil, fmt.Errorf("%q: tmux new-session started no process", argv)
	}

	done := waitFor(ctx, tree.Leader.Wait)
	select {
	case <-ctx.Done():
		_ = tree.Leader.Kill() //nolint:errcheck // a client already gone needs no kill; the server broke away and runs on
		<-done
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%q: did not answer in %s", argv, limit)
		}
		return nil, fmt.Errorf("%q: %w", argv, ctx.Err())
	case w := <-done:
		if w.err != nil {
			return nil, fmt.Errorf("%q: waiting for tmux new-session: %w", argv, w.err)
		}
		out, err := printed(capture, argv, maxOut)
		if err != nil {
			return nil, err
		}
		if code := w.st.ExitCode(); code != 0 {
			msg := string(out)
			if len(msg) > 512 {
				msg = msg[:512]
			}
			return out, &ExitError{Argv: argv, Status: code, Stderr: msg}
		}
		return out, nil
	}
}

// waited is how the client ended, or why that could not be read.
type waited struct {
	st  *os.ProcessState
	err error
}

// waitFor runs wait in a goroutine of ctx's step and hands on what it said,
// once. A panic in it ends that step alone and is the error handed on, so the
// caller never waits for an answer that can't come.
func waitFor(ctx context.Context, wait func() (*os.ProcessState, error)) <-chan waited {
	done := make(chan waited, 1)
	go func() {
		var w waited
		w.err = step.Guard(ctx, func() (err error) {
			w.st, err = wait()
			return err
		})()
		done <- w
	}()
	return done
}

// printed is what the client wrote to capture, refused past maxOut.
func printed(capture io.ReadSeeker, argv []string, maxOut int) ([]byte, error) {
	if _, err := capture.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("%q: reading tmux's output: %w", argv, err)
	}
	out, err := io.ReadAll(io.LimitReader(capture, int64(maxOut)+1))
	if err != nil {
		return nil, fmt.Errorf("%q: reading tmux's output: %w", argv, err)
	}
	if len(out) > maxOut {
		return nil, fmt.Errorf("%q: printed more than %d bytes", argv, maxOut)
	}
	return out, nil
}

// serverTree is how startServer starts the server: Breakaway takes it out of
// the worker's job, and AllowBreakaway lets a run a session starts with skein
// job --detach leave the server's in turn, without which every one started
// from an agent's shell on Windows is refused. skein keeps no hold on the
// server's tree that a process leaving it could escape.
func serverTree(path string, args []string, dir string, env []string, out *os.File) proc.Detached {
	return proc.Detached{Path: path, Args: args, Dir: dir, Env: env, Output: out, Breakaway: true, AllowBreakaway: true, Priority: proc.PriorityReset}
}

// startBrokenAway starts d through start and keeps it out of the caller's job
// (d.Breakaway). Where the system cannot hold d's priority, as Unix does from a
// caller whose nice is not 0, it starts again at the caller's own
// (PriorityNormal), as the worker does for its own run (worker.runAtLow). Where
// a job in the chain allows no breakaway, nothing started and the session would
// die with the worker, so it says that plainly (ErrNoBreakaway).
func startBrokenAway(start func(proc.Detached) (proc.Tree, error), d proc.Detached) (proc.Tree, error) {
	tree, err := start(d)
	if errors.Is(err, proc.ErrNotHeld) && d.Priority != proc.PriorityNormal {
		d.Priority = proc.PriorityNormal
		tree, err = start(d)
	}
	if errors.Is(err, proc.ErrNoBreakaway) {
		return proc.Tree{}, fmt.Errorf("the session host could not start outside skein's job, so its sessions would die when the worker ends: %w", err)
	}
	return tree, err
}

// serverEnv is the environment new-session runs in: environLess's, with the
// warm pool off whatever e says of it.
func serverEnv(e environ.Env, unset []string) []string {
	return append(environLess(e, append(slices.Clone(unset), noWarmPool)), noWarmPool+"=1")
}

// environLess is e's environment less the variables unset names, for tmux's
// own. A detached start reads a nil Env as a bare one, so the whole
// environment is always passed.
func environLess(e environ.Env, unset []string) []string {
	return slices.DeleteFunc(e.List(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(unset, func(u string) bool { return strings.EqualFold(u, k) })
	})
}
