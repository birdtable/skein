package claudebg

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// A hosted is the launcher on the claude stand-in, in a config home, a
// state folder and a calls log of the test's own.
type hosted struct {
	*Launcher
	home string
	log  string
}

// onTheFake is the launcher running the stand-in SKEIN_CLAUDE names. Every
// session still running when the test ends is stopped, so no process of
// the stand-in outlives it.
func onTheFake(t *testing.T) hosted {
	t.Helper()
	h := hosted{home: isolate.TempDir(t), log: filepath.Join(isolate.TempDir(t), "calls.log")}
	t.Setenv("SKEIN_CLAUDE", standin.Place(t, isolate.TempDir(t), Name))
	t.Setenv("CLAUDE_CONFIG_DIR", h.home)
	t.Setenv("FAKE_CLAUDE_LOG", h.log)
	h.Launcher = &Launcher{Run: Exec, Records: isolate.TempDir(t)}
	t.Cleanup(func() {
		t.Helper()
		ctx := context.WithoutCancel(t.Context())
		h.mode(t, "")
		ss, err := h.sessions(ctx)
		if err != nil {
			t.Errorf("the stand-in's sessions were not read, so none was stopped: %v", err)
		}
		for key := range live(ss) {
			if err := h.stop(ctx, key); err != nil {
				t.Errorf("stopping %s: %v", key, err)
			}
		}
	})
	return h
}

// mode makes the stand-in answer in mode from now on, "" as claude does.
func (h hosted) mode(t *testing.T, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.home, "fake-mode"), []byte(mode+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// calls are the stand-in's calls so far, each without its home.
func (h hosted) calls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(h.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		_, call, _ := strings.Cut(line, " ")
		out = append(out, call)
	}
	return out
}

// in is a file of the stand-in's own folder for the session key.
func (h hosted) in(t *testing.T, key, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.home, "fake-bg", key, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// runsAs is the pid of the process the stand-in runs the session key as,
// read from the stand-in's folder and never through the launcher.
func (h hosted) runsAs(key string) (int, error) {
	b, err := os.ReadFile(filepath.Join(h.home, "fake-bg", key, "pid"))
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

// plant starts a background session called name in dir, "" for the test's
// own folder, through the stand-in and not the launcher, under the short id
// key: one skein did not start.
func (h hosted) plant(t *testing.T, dir, key, name string) {
	t.Helper()
	argv := []string{envWord, "FAKE_CLAUDE_BG_ID=" + key, Name, "--bg", "--name=" + name}
	if dir != "" {
		argv = append([]string{envWord, "-C", dir}, argv[1:]...)
	}
	if _, err := Exec(t.Context(), argv); err != nil {
		t.Fatalf("a session skein did not start: %v", err)
	}
}

// listed is the stand-in's entry for the session key in claude's list.
func (h hosted) listed(t *testing.T, key string) session {
	t.Helper()
	ss, err := h.sessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range ss {
		if s.key() == key {
			return s
		}
	}
	t.Fatalf("claude lists no session %s: %+v", key, ss)
	return session{}
}

// held is what State reads of h's session now.
func (h hosted) held(t *testing.T, of spec.Handle) spec.Hold {
	t.Helper()
	hold, _, err := h.State(t.Context(), of)
	if err != nil {
		t.Fatalf("State of %s: %v", of.Key, err)
	}
	return hold.Is
}

// settled is the proof of an agent clean, pushed and stood down.
func settled() spec.Settled {
	zero := 0
	return spec.Settled{Agent: "builder-2", Dirty: &zero, Unpushed: &zero, StoodDown: true}
}

// builder is a start of the agent builder-2 in dir, as the runtime builds
// one.
func builder(dir string) spec.Command {
	return spec.Command{
		Argv: []string{Name, "--session-id", sid, "--name=acme_builder-2", "--model", "opus", "--", "Pick up ticket 41."},
		Dir:  dir, Env: map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"},
	}
}

// begun is a session started for acme's builder-2, or the test's end.
func (h hosted) begun(t *testing.T) spec.Handle {
	t.Helper()
	got, err := h.Start(t.Context(), "acme", "builder-2", builder(isolate.TempDir(t)))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return got
}

// keys are hs's keys.
func keys(hs []spec.Handle) []string {
	out := make([]string, 0, len(hs))
	for _, h := range hs {
		out = append(out, h.Key)
	}
	return out
}
