package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// recording is a Runner that keeps every argv it is given and hands it on.
type recording struct {
	mu    sync.Mutex
	calls [][]string
	next  spec.Runner
}

func (r *recording) run(ctx context.Context, argv []string) ([]byte, error) {
	r.mu.Lock()
	r.calls = append(r.calls, slices.Clone(argv))
	r.mu.Unlock()
	return r.next(ctx, argv)
}

func (r *recording) reached() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// oneLine is the remote line of argv, a call to host: argv must be ssh's
// fixed options and the host, then exactly one argument.
func oneLine(t testing.TB, host string, argv []string) string {
	t.Helper()
	pre := Argv(host)
	if len(argv) != len(pre)+1 || !slices.Equal(argv[:len(pre)], pre) {
		t.Fatalf("ssh was given %q, want %q and one remote line", argv, pre)
	}
	return argv[len(pre)]
}

// split is line read back into words as a POSIX shell reads the words Quote
// writes: spaces between words, single quotes around literal text, and a
// backslash outside them taking the next byte as it is.
func split(t testing.TB, line string) []string {
	t.Helper()
	var words []string
	var w strings.Builder
	in, quoted := false, false
	for i := 0; i < len(line); i++ {
		switch b := line[i]; {
		case quoted && b == '\'':
			quoted = false
		case quoted:
			w.WriteByte(b)
		case b == '\'':
			quoted, in = true, true
		case b == '\\' && i+1 < len(line):
			i++
			w.WriteByte(line[i])
			in = true
		case b == ' ':
			if in {
				words = append(words, w.String())
				w.Reset()
				in = false
			}
		default:
			if !strings.ContainsRune(safe, rune(b)) {
				t.Fatalf("%q goes bare in %q, and a shell reads it as more than itself", b, line)
			}
			w.WriteByte(b)
			in = true
		}
	}
	if quoted {
		t.Fatalf("%q leaves a quote open", line)
	}
	if in {
		words = append(words, w.String())
	}
	return words
}

// Every word comes back from the remote shell as the word it was: a space, a
// quote, a #, a tab, a $, a leading = (zsh's command path) and the empty word
// included.
//
// What it costs when this fails: the remote shell splits an agent's name or
// expands a word in its command line, and the session starts under another
// name, or runs another command, than skein asked for.
func TestQuote(t *testing.T) {
	t.Parallel()
	words := []string{"tmux", "builder 2", "it's", "", "#{session_name}\t#{@skein-agent}", "=acme_hub:", "$HOME", "`id`", "a\\b", "*", "~", "a;b", "line\nbreak", "''", "-e", "K=V"}
	if got := split(t, Line(words)); !slices.Equal(got, words) {
		t.Errorf("Line read back as %q, want %q", got, words)
	}
	for w, want := range map[string]string{"acme_hub": "acme_hub", "builder 2": "'builder 2'", "it's": `'it'\''s'`, "": "''", "=acme_hub:": "'=acme_hub:'"} {
		if got := Quote(w); got != want {
			t.Errorf("Quote(%q) = %s, want %s", w, got, want)
		}
	}
}

// A start through the fake ssh sends each tmux command as one remote line,
// quoted, so an agent whose name has a space starts as that one name, with
// its labels and remain-on-exit, and the handle keeps the host.
//
// What it costs when this fails: the remote shell splits the line, so tmux
// starts a session called "acme_builder" running "2", or labels nothing, and
// no later list on that host finds the agent skein started (R2).
func TestStart(t *testing.T) { //nolint:paralleltest // serial: fakeSSH sets SKEIN_SSH and its folder in the environment
	dir := fakeSSH(t)
	rec := &recording{next: Exec}
	l := &Launcher{Host: "box", Run: rec.run}
	c := spec.Command{Argv: []string{"claude", "--name", "builder 2"}, Dir: "/srv/acme", Env: map[string]string{"SKEIN_AGENT": "builder 2"}}
	h, err := l.Start(t.Context(), "acme", "builder 2", c)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	for _, argv := range rec.calls {
		oneLine(t, "box", argv)
	}
	b, err := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"-o BatchMode=yes -o ConnectTimeout=10 -- box tmux new-session -d -s 'acme_builder 2' -c /srv/acme -e 'SKEIN_AGENT=builder 2' -- env -u CLAUDE_CONFIG_DIR claude --name 'builder 2'",
		"-o BatchMode=yes -o ConnectTimeout=10 -- box tmux set-option -t '=acme_builder 2:' @skein-project acme",
		"-o BatchMode=yes -o ConnectTimeout=10 -- box tmux set-option -t '=acme_builder 2:' @skein-agent 'builder 2'",
		"-o BatchMode=yes -o ConnectTimeout=10 -- box tmux set-option -t '=acme_builder 2:' remain-on-exit on",
	}
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
		t.Errorf("the fake ssh was sent\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var s handleState
	if h.Launcher != "ssh" || h.Agent != "builder 2" || h.Key != "acme_builder 2" || json.Unmarshal(h.State, &s) != nil || s.Host != "box" {
		t.Errorf("the handle %+v (%s), want ssh's acme_builder 2 on box", h, h.State)
	}
	if cmd, ok := l.Open(h); !ok || !slices.Equal(cmd.Argv, []string{"ssh", "-t", "--", "box", "tmux attach-session -t '=acme_builder 2'"}) {
		t.Errorf("Open: %q, %v", cmd.Argv, ok)
	}
}

// A host ssh cannot reach (its own exit 255) reads as unknown: its list and
// its sessions outside are errors, never none, each agent's state there is
// unread, never gone, and a start or a stop there is refused.
//
// What it costs when this fails: a machine that drops off the network reads
// as one with no agents, so skein starts every agent again somewhere else
// while the first ones still run, or calls a live agent gone (R4, R5).
func TestUnreachable(t *testing.T) {
	fakeSSH(t)
	t.Setenv("SKEIN_FAKE_SSH_FAIL", "down")
	ctx := t.Context()
	l := &Launcher{Host: "down"}
	if _, err := l.Start(ctx, "acme", "builder-2", spec.Command{Argv: []string{"claude"}}); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a start there: %v, want ErrUnreachable", err)
	}
	if hs, err := l.List(ctx, "acme"); !errors.Is(err, ErrUnreachable) || hs != nil {
		t.Errorf("its list: %v, %v, want ErrUnreachable and no list", hs, err)
	}
	if outs, err := l.Outside(ctx, "acme"); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
		t.Errorf("its sessions outside: %v, %v, want ErrOutsideUnread and no list", outs, err)
	}
	h := spec.NewHandle("ssh", "builder-2", "acme_builder-2", handleState{Host: "down"})
	if hold, _, err := l.State(ctx, h); hold.Is != spec.HoldUnread || !errors.Is(err, ErrUnreachable) {
		t.Errorf("an agent's state there: %+v, %v, want unread and ErrUnreachable", hold, err)
	}
	zero := 0
	if err := l.CloseSettled(ctx, h, 0, spec.Settled{Agent: "builder-2", Dirty: &zero, Unpushed: &zero, StoodDown: true}); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a stop there: %v, want ErrUnreachable", err)
	}
}

// remoteTmux is a machine's tmux behind ssh, in memory: each call must be
// ssh's argv with one remote line, which it reads back as a shell would and
// answers as tmux does, with exit 1 for a session it does not hold.
type remoteTmux struct {
	t        testing.TB
	host     string
	mu       sync.Mutex
	sessions map[string]map[string]string // name: its options
}

func (r *remoteTmux) run(_ context.Context, argv []string) ([]byte, error) {
	words := split(r.t, oneLine(r.t, r.host, argv))
	if len(words) < 2 || words[0] != "tmux" {
		r.t.Fatalf("the remote line %q is not tmux's", words)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	noSession := &ExitError{Argv: argv, Status: 1, Stderr: "can't find session"}
	target := func() string {
		i := slices.Index(words, "-t")
		if i < 0 || i+1 >= len(words) {
			return ""
		}
		return strings.TrimSuffix(strings.TrimPrefix(words[i+1], "="), ":")
	}
	switch words[1] {
	case "new-session":
		r.sessions[words[slices.Index(words, "-s")+1]] = map[string]string{}
	case "set-option":
		opts, ok := r.sessions[target()]
		if !ok {
			return nil, noSession
		}
		opts[words[len(words)-2]] = words[len(words)-1]
	case "has-session", "send-keys":
		if _, ok := r.sessions[target()]; !ok {
			return nil, noSession
		}
	case "kill-session":
		if _, ok := r.sessions[target()]; !ok {
			return nil, noSession
		}
		delete(r.sessions, target())
	case "list-sessions":
		var b strings.Builder
		for name, o := range r.sessions {
			fmt.Fprintf(&b, "%s\t%s\t%s\n", name, o["@skein-project"], o["@skein-agent"])
		}
		return []byte(b.String()), nil
	case "list-panes":
		if _, ok := r.sessions[target()]; !ok {
			return nil, noSession
		}
		return []byte("0 0\n"), nil
	default:
		r.t.Fatalf("the remote tmux was asked %q", words)
	}
	return nil, nil
}

// The ssh launcher keeps the Launcher contract over a remote tmux in
// memory, every call one quoted remote line after ssh's options: what it
// started is listed by its labels and gone after a settled stop, a session
// a person made there is listed outside and never closed (R2), and an
// unsettled stop touches nothing (R3).
//
// What it costs when this fails: an agent on another machine is started,
// listed or stopped by rules the agents on this one are not held to.
func TestContract(t *testing.T) {
	t.Parallel()
	contract.Launcher(t, func(t *testing.T) contract.LauncherCase {
		t.Helper()
		remote := &remoteTmux{t: t, host: "box", sessions: map[string]map[string]string{}}
		rec := &recording{next: remote.run}
		l := &Launcher{Host: "box", Run: rec.run}
		return contract.LauncherCase{
			Launcher: l, Project: "acme", Agent: "builder-2", Runs: true,
			Command: spec.Command{Argv: []string{"claude", "--name", "builder-2"}, Dir: "/srv/acme"},
			Reached: rec.reached,
			PlantOutside: func() spec.Handle {
				remote.mu.Lock()
				defer remote.mu.Unlock()
				remote.sessions["acme_mine"] = map[string]string{}
				return spec.NewHandle(l.Name(), "mine", "acme_mine", handleState{Host: "box"})
			},
		}
	})
}

// A remote tmux that holds no such session (its exit 1) is gone, and a host
// that could not be reached is unread: the two never read as each other.
//
// What it costs when this fails: a closed agent reads as unknown forever, or
// a host that dropped off reads as one whose agents all ended.
func TestGoneIsNotUnread(t *testing.T) {
	t.Parallel()
	remote := &remoteTmux{t: t, host: "box", sessions: map[string]map[string]string{}}
	l := &Launcher{Host: "box", Run: remote.run}
	h := spec.NewHandle("ssh", "builder-2", "acme_builder-2", handleState{Host: "box"})
	if hold, _, err := l.State(t.Context(), h); hold.Is != spec.HoldGone || err != nil {
		t.Errorf("a session the remote tmux does not hold: %+v, %v, want gone", hold, err)
	}
	if err := l.Close(t.Context(), h, 0); err != nil {
		t.Errorf("closing a closed session: %v", err)
	}
	if _, err := l.hostOf(spec.NewHandle("ssh", "builder-2", "acme_builder-2", nil)); err == nil {
		t.Error("a handle that names no host was read")
	}
}
