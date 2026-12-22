package claudebg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A session started by the Engine's worker does not carry the Engine's
// markers on that worker, while the rest of the environment still reaches it.
//
// What it costs when this fails: every agent takes itself for the Engine's
// worker, and its "skein log now" and "skein start" act as the worker's.
func TestASessionNeverCarriesTheEnginesMarkers(t *testing.T) {
	h := onTheFake(t)
	t.Setenv("SKEIN_ENGINE_FLEET", "acme")
	t.Setenv("SKEIN_WATCH_UNIT", "unit")
	t.Setenv("CLAUDEBG_KEPT", "kept")
	// a start with an environment of its own, and one with none
	bare := builder(isolate.TempDir(t))
	bare.Dir, bare.Env = "", nil
	for agent, c := range map[string]spec.Command{"builder-2": builder(isolate.TempDir(t)), "builder-3": bare} {
		got, err := h.Start(t.Context(), "acme", agent, c)
		if err != nil {
			t.Fatal(err)
		}
		env := "\n" + h.in(t, got.Key, "environ")
		if !strings.Contains(env, "\nCLAUDEBG_KEPT=kept\n") {
			t.Fatalf("%s: the session's environment was not read, so this shows nothing:%s", agent, env)
		}
		for _, v := range []string{"SKEIN_ENGINE_FLEET", "SKEIN_WATCH_UNIT"} {
			if strings.Contains(env, "\n"+v+"=") {
				t.Errorf("%s: the session carries %s", agent, v)
			}
		}
	}
}

// bgStarts is how many background starts ran in calls.
func bgStarts(calls []string) int {
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, "--bg") {
			n++
		}
	}
	return n
}

// after is a Runner that runs then once each background start has run.
func after(run spec.Runner, then func()) spec.Runner {
	return func(ctx context.Context, argv []string) ([]byte, error) {
		out, err := run(ctx, argv)
		if slices.Contains(argv, "--bg") {
			then()
		}
		return out, err
	}
}

// Where claude prints no line that names the session and a person starts one
// of the same name in the same folder meanwhile, skein takes neither: the
// start fails and names both, and a retry fails the same way and starts
// nothing. Once one is left it is skein's.
//
// What it costs when this fails: skein records a person's session as its
// agent's, types a stand-down at it and closes it (R2).
func TestAPersonsSessionStartedMeanwhileIsNotTaken(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	dir := isolate.TempDir(t)
	h.mode(t, "mute")
	h.Run = after(Exec, func() { h.plant(t, dir, "person", "acme_builder-2") })
	_, err := h.Start(t.Context(), "acme", "builder-2", builder(dir))
	if err == nil || !strings.Contains(err.Error(), "person") {
		t.Fatalf("a start with a person's session beside it: %v, want it failed, naming both", err)
	}
	h.Run = Exec
	if _, err := h.Start(t.Context(), "acme", "builder-2", builder(dir)); err == nil {
		t.Error("the retry picked one of the two")
	}
	if n := bgStarts(h.calls(t)); n != 2 {
		t.Fatalf("%d background starts ran, want the agent's and the person's alone", n)
	}
	if outs, err := h.Outside(t.Context(), "acme"); err != nil || len(outs) != 2 {
		t.Errorf("Outside: %+v, %v; want both, since skein knows neither for its own", outs, err)
	}
	if err := h.stop(t.Context(), "person"); err != nil {
		t.Fatal(err)
	}
	got, err := h.Start(t.Context(), "acme", "builder-2", builder(dir))
	if err != nil || got.Key == "person" {
		t.Fatalf("with one session left: %+v, %v; want the agent's own", got, err)
	}
}

// A person's session that ran before the start is never the one it made,
// even where claude made none and theirs is the only one of that name there.
//
// What it costs when this fails: a start that did nothing takes over the
// session a person has open in the agent's folder (R2).
func TestASessionThatRanBeforeTheStartIsNotTaken(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	dir := isolate.TempDir(t)
	h.plant(t, dir, "person", "acme_builder-2")
	h.Run = func(ctx context.Context, argv []string) ([]byte, error) {
		if slices.Contains(argv, "--bg") {
			return nil, nil // claude exits 0, says nothing and starts nothing
		}
		return Exec(ctx, argv)
	}
	if got, err := h.Start(t.Context(), "acme", "builder-2", builder(dir)); !errors.Is(err, errNoSession) {
		t.Errorf("a start that made nothing: %+v, %v; want errNoSession", got, err)
	}
	if hs, err := h.List(t.Context(), "acme"); err != nil || len(hs) != 0 {
		t.Errorf("List holds a person's session: %v, %v", keys(hs), err)
	}
	h.Run = Exec
	if got, err := h.Start(t.Context(), "acme", "builder-2", builder(dir)); err != nil || got.Key == "person" {
		t.Errorf("the next start: %+v, %v; want a session of its own", got, err)
	}
}

// A start whose session claude did not name while its list could not be read
// is remembered: the retry finds that session and records it, and starts no
// second one.
//
// What it costs when this fails: the first session runs on with no record,
// read as a person's, and the retry starts a second agent in the same
// worktree.
func TestARetryFindsTheSessionAFailedStartLeftRunning(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	dir := isolate.TempDir(t)
	h.mode(t, "mute")
	h.Run = after(Exec, func() { h.mode(t, "garbage") })
	if _, err := h.Start(t.Context(), "acme", "builder-2", builder(dir)); err == nil {
		t.Fatal("a start nobody could read was reported as started")
	}
	h.Run = Exec
	if _, err := h.Start(t.Context(), "acme", "builder-2", builder(dir)); err == nil {
		t.Error("a retry went ahead while claude's list was unread")
	}
	h.mode(t, "")
	got, err := h.Start(t.Context(), "acme", "builder-2", builder(dir))
	if err != nil {
		t.Fatal(err)
	}
	if n := bgStarts(h.calls(t)); n != 1 {
		t.Errorf("%d background starts ran, want the first alone", n)
	}
	if hs, err := h.List(t.Context(), "acme"); err != nil || !slices.Equal(keys(hs), []string{got.Key}) {
		t.Errorf("List: %v, %v; want %s", keys(hs), err, got.Key)
	}
	// it is settled: once closed, the next start is a new session
	if err := h.Close(t.Context(), got, 0); err != nil {
		t.Fatal(err)
	}
	if again, err := h.Start(t.Context(), "acme", "builder-2", builder(dir)); err != nil || again.Key == got.Key {
		t.Errorf("the start after a close: %+v, %v; want a new session", again, err)
	}
}

// A session whose record cannot be kept and that claude then fails to stop is
// said to still run, by its id, beside the record's own error, and a start
// that was cancelled still stops it.
//
// What it costs when this fails: a session runs on with no record, and
// nothing on screen tells the person it is there.
func TestAStopThatFailsIsSaid(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	// a folder where the agent's record would be
	if err := os.MkdirAll(filepath.Join(h.Records, "acme", recordsFolder, "builder-2.json", "in"), 0o700); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("the stop was refused")
	h.Run = func(ctx context.Context, argv []string) ([]byte, error) {
		if slices.Contains(argv, "stop") {
			return nil, refused
		}
		return Exec(ctx, argv)
	}
	_, err := h.Start(t.Context(), "acme", "builder-2", builder(isolate.TempDir(t)))
	if !errors.Is(err, refused) || !strings.Contains(err.Error(), "still runs") || !strings.Contains(err.Error(), "keeping the record") {
		t.Errorf("a failed stop after a failed record: %v; want both said", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	stopped := false
	h.Run = func(ctx context.Context, argv []string) ([]byte, error) {
		if slices.Contains(argv, "stop") {
			stopped = ctx.Err() == nil
		}
		out, err := Exec(context.WithoutCancel(ctx), argv)
		if slices.Contains(argv, "--bg") {
			cancel()
		}
		return out, err
	}
	if err := os.MkdirAll(filepath.Join(h.Records, "acme", recordsFolder, "builder-3.json", "in"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Start(ctx, "acme", "builder-3", builder(isolate.TempDir(t))); err == nil || !stopped {
		t.Errorf("a cancelled start: %v, stopped with a live context: %v", err, stopped)
	}
}

// A session is a start's only where nothing says otherwise: begun while the
// start could run, not there before it, of its name and in its folder, or
// under the session id it resumes. A start with no name knows none for its
// own, and says so where one could be.
//
// What it costs when this fails: a retry days later takes a session a person
// opened since for the agent's (R2).
func TestASessionIsAStartsOnlyWhereNothingSaysOtherwise(t *testing.T) {
	t.Parallel()
	at, dir := time.UnixMilli(1797904232000), isolate.TempDir(t)
	s := func(key, name string, later time.Duration) session {
		return session{PID: 7, ID: key, Kind: background, SessionID: "sid-" + key, Name: name, Cwd: dir, StartedAt: at.Add(later).UnixMilli()}
	}
	named, unnamed := starting{Name: "hub", Dir: dir, At: at, Before: []string{"old"}}, starting{Dir: dir, At: at}
	elsewhere, stopped := s("a", "hub", 0), s("a", "hub", 0)
	elsewhere.Cwd, stopped.PID = isolate.TempDir(t), 0
	for what, c := range map[string]struct {
		p    starting
		ss   []session
		key  string
		want error
	}{
		"its own":                  {named, []session{s("a", "hub", time.Second), s("old", "hub", time.Second)}, "a", nil},
		"in the same millisecond":  {named, []session{s("a", "hub", 0)}, "a", nil},
		"begun before it":          {named, []session{s("a", "hub", -time.Millisecond)}, "", errNoSession},
		"begun after it could run": {named, []session{s("a", "hub", ExecTimeout+time.Second)}, "", errNoSession},
		"another name":             {named, []session{s("a", "hub-2", 0)}, "", errNoSession},
		"another folder":           {named, []session{elsewhere}, "", errNoSession},
		"stopped":                  {named, []session{stopped}, "", errNoSession},
		"two":                      {named, []session{s("a", "hub", 0), s("b", "hub", 0)}, "", errUnsure},
		"no name to know it by":    {unnamed, []session{s("a", "x", 0)}, "", errUnsure},
		"the session it resumes":   {starting{Resume: "sid-a", Name: "hub", Dir: dir, At: at}, []session{s("a", "x", -time.Hour), s("b", "hub", 0)}, "a", nil},
		"a resume already running": {starting{Resume: "sid-a", Dir: dir, At: at, Before: []string{"a"}}, []session{s("a", "x", 0)}, "", errNoSession},
	} {
		if got, err := c.p.made(c.ss); !errors.Is(err, c.want) || got.key() != c.key {
			t.Errorf("%s: %q, %v; want %q, %v", what, got.key(), err, c.key, c.want)
		}
	}
}
