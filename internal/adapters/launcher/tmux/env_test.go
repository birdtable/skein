package tmux

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Every agent's command starts through env -u, which takes the Engine's
// markers out of the session always, and the config home too unless -e gives
// the agent one of its own, since -e sets a variable and cannot unset one.
//
// What it costs when this fails: an agent inherits the worker's
// SKEIN_ENGINE_FLEET and takes itself for the worker, or a
// default-home agent runs in the worker's config home.
func TestHomeEnv(t *testing.T) {
	t.Parallel()
	argv := []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110"}
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"default home": {
			env:  map[string]string{"SKEIN_AGENT": "builder-2"},
			want: "tmux new-session -d -s acme_builder-2 -e SKEIN_AGENT=builder-2 -- env -u SKEIN_ENGINE_FLEET -u SKEIN_WATCH_UNIT -u CLAUDE_CONFIG_DIR sh -c 'umask g-w,o-w; exec \"$@\"' sh claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110",
		},
		"no environment": {
			want: "tmux new-session -d -s acme_builder-2 -- env -u SKEIN_ENGINE_FLEET -u SKEIN_WATCH_UNIT -u CLAUDE_CONFIG_DIR sh -c 'umask g-w,o-w; exec \"$@\"' sh claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110",
		},
		"labelled home": {
			env:  map[string]string{"SKEIN_AGENT": "builder-2", spec.ConfigDirVar: "/h/work"},
			want: "tmux new-session -d -s acme_builder-2 -e CLAUDE_CONFIG_DIR=/h/work -e SKEIN_AGENT=builder-2 -- env -u SKEIN_ENGINE_FLEET -u SKEIN_WATCH_UNIT sh -c 'umask g-w,o-w; exec \"$@\"' sh claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := &recorder{}
			if _, err := (&Launcher{Run: r.run}).Start(context.Background(), "acme", "builder-2", spec.Command{Argv: argv, Env: tc.env}); err != nil {
				t.Fatal(err)
			}
			got := started(t, r.ran)
			if len(got) == 0 || got[0] != tc.want {
				t.Errorf("ran %q\nwant  %q", strings.Join(got, "\n"), tc.want)
			}
		})
	}
}

// A command with no argv is left alone: there is nothing for env to run.
func TestHomeEnvLeavesAnEmptyCommand(t *testing.T) {
	t.Parallel()
	if got := homeArgv(nil, nil); len(got) != 0 {
		t.Errorf("homeArgv of nothing = %q", got)
	}
}

// The Engine marks its worker's environment with SKEIN_ENGINE_FLEET and
// SKEIN_WATCH_UNIT, and psmux hands a worker-started session that
// environment, so the launcher strips both from every agent session: on a
// machine with an env program through "env -u", and on one without (a
// Windows PC) by taking them out of the environment it runs tmux in. Drop
// either from homeArgv and this goes red.
//
// What it costs when this fails: every agent takes itself for the Engine's
// worker, and its "skein log now" and "skein agent start" act as the worker's.
func TestAnAgentSessionNeverCarriesTheEngineMarkers(t *testing.T) {
	t.Parallel()
	leaked := []string{engineFleetVar, watchUnitVar}
	cmd := homeArgv(map[string]string{"SKEIN_AGENT": "builder-2"}, []string{"claude"})
	start := []string{"tmux", "new-session", "-d", "-s", "acme_builder-2", "-e", "SKEIN_AGENT=builder-2", "--"}
	argv := slices.Concat(start, cmd)

	// A machine with an env program: the session runs "env -u NAME" for each
	// marker, and the argv goes to tmux as it is.
	head := []string{"env", "-u", engineFleetVar, "-u", watchUnitVar}
	if len(cmd) < len(head) || !slices.Equal(cmd[:len(head)], head) {
		t.Errorf("the agent's command does not start by unsetting the markers: %q", cmd)
	}
	if out, unset := sessionEnv(argv, func() bool { return true }); !slices.Equal(out, argv) || unset != nil {
		t.Errorf("with an env program sessionEnv changed the command: out %q, unset %q", out, unset)
	}

	// A Windows PC, no env program: the markers come out of tmux's own
	// environment instead, and the session's command names neither.
	out, unset := sessionEnv(argv, func() bool { return false })
	for _, v := range leaked {
		if !slices.Contains(unset, v) {
			t.Errorf("tmux's environment keeps %s for the session: unset %q", v, unset)
		}
		if slices.Contains(out, v) {
			t.Errorf("the session's command still names %s: %q", v, out)
		}
	}
}

// On Windows a session's command and a window's lose the words that narrow
// their umask, and with no env program the session's its "env -u" too; on every
// other system both go to tmux as they are.
//
// What it costs when this fails: on a Windows PC each session starts through
// an sh that may not be there; or on Linux its files are group-writable.
func TestSystemArgv(t *testing.T) {
	t.Parallel()
	start := []string{"tmux", "new-session", "-d", "-s", "acme_hub", "--"}
	line := slices.Concat(start, homeArgv(nil, []string{"claude"}))
	if got := systemArgv(line, '/'); !slices.Equal(got, line) {
		t.Errorf("on a Unix: %q", got)
	}
	got, _ := sessionEnv(systemArgv(line, '\\'), func() bool { return false })
	if want := slices.Concat(start, []string{"claude"}); !slices.Equal(got, want) {
		t.Errorf("on Windows: %q, want %q", got, want)
	}
	window := []string{"tmux", "new-window", "-d", "--"}
	if got, want := systemArgv(slices.Concat(window, spec.Narrowed([]string{"skein"})), '\\'), slices.Concat(window, []string{"skein"}); !slices.Equal(got, want) {
		t.Errorf("a window on Windows: %q, want %q", got, want)
	}
}

// Where the machine has an env program a new-session goes to tmux as Start
// wrote it. Where it has none, as on a Windows PC, the command loses its
// "env -u NAME" words and NAME is to be taken from tmux's own environment.
// Nothing else is touched: a labelled agent's command, any other tmux call,
// an agent whose own program is called env, and an env with nothing to run.
//
// What it costs when this fails: on a Windows PC every default-home agent's
// session runs "env", which is not there, and dies at once; or on a Mac the
// command loses its env -u and the agent runs in another account's home.
func TestSessionEnv(t *testing.T) {
	t.Parallel()
	start := []string{"tmux", "new-session", "-d", "-s", "acme_hub", "-c", "/w/hub", "-e", "SKEIN_AGENT=hub", "--"}
	through := slices.Concat(start, []string{"env", "-u", spec.ConfigDirVar, "claude", "--", "Pick up -- your next ticket."})
	bare := slices.Concat(start, []string{"claude", "--", "Pick up -- your next ticket."})
	rows := []struct {
		name   string
		argv   []string
		hasEnv bool
		want   []string
		unset  []string
	}{
		{"an env program", through, true, through, nil},
		{"no env program", through, false, bare, []string{spec.ConfigDirVar}},
		{"a labelled home, no env program", bare, false, bare, nil},
		{"another call, no env program", []string{"tmux", "new-window", "-d", "--", "env", "-u", "X", "sh"}, false, []string{"tmux", "new-window", "-d", "--", "env", "-u", "X", "sh"}, nil},
		{"an agent whose program is env", slices.Concat(start, []string{"env", "A=b", "claude"}), false, slices.Concat(start, []string{"env", "A=b", "claude"}), nil},
		{"an env with nothing to run", slices.Concat(start, []string{"env", "-u", "X"}), false, slices.Concat(start, []string{"env", "-u", "X"}), nil},
		{"no command", []string{"tmux", "new-session", "-d", "-s", "skein-probe-1"}, false, []string{"tmux", "new-session", "-d", "-s", "skein-probe-1"}, nil},
		{"a list", []string{"tmux", "list-sessions"}, false, []string{"tmux", "list-sessions"}, nil},
		{"nothing", nil, false, nil, nil},
	}
	for _, c := range rows {
		given := slices.Clone(c.argv)
		got, unset := sessionEnv(c.argv, func() bool { return c.hasEnv })
		if !slices.Equal(got, c.want) || !slices.Equal(unset, c.unset) {
			t.Errorf("%s:\n got %q, unset %q\nwant %q, unset %q", c.name, got, unset, c.want, c.unset)
		}
		if !slices.Equal(c.argv, given) {
			t.Errorf("%s: the caller's argv was changed: %q", c.name, c.argv)
		}
	}
	asked := 0
	sessionEnv([]string{"tmux", "list-sessions"}, func() bool { asked++; return true })
	sessionEnv(bare, func() bool { asked++; return true })
	if asked != 0 {
		t.Errorf("the env program was looked for %d times by calls that start through none", asked)
	}
}

// The variable a session is to lack is gone from the environment tmux runs
// in, whatever case the system wrote its name in, and every other variable
// is still there; with nothing to unset tmux gets the variable as it is.
//
// What it costs when this fails: on a Windows PC, where psmux hands a
// session its caller's environment, a default-home agent runs in the config
// home of whoever started skein.
func TestRunTakesAVariableOutOfTmuxsEnvironment(t *testing.T) {
	t.Setenv(spec.ConfigDirVar, "/h/work")
	t.Setenv("SKEIN_KEPT", "kept")
	prog := fake.Program(t, isolate.TempDir(t), "tmux", fake.PrintEnv(spec.ConfigDirVar, "SKEIN_KEPT"))
	argv := []string{"tmux", "new-session"}
	rows := []struct {
		unset []string
		want  string
	}{
		{nil, "/h/work|kept"},
		{[]string{spec.ConfigDirVar}, "unset|kept"},
		{[]string{strings.ToLower(spec.ConfigDirVar)}, "unset|kept"},
		{[]string{"SKEIN_NOT_SET"}, "/h/work|kept"},
	}
	for _, c := range rows {
		out, err := run(context.Background(), prog, argv, c.unset, time.Minute, ExecMaxOutput)
		if err != nil || string(out) != c.want {
			t.Errorf("unset %q: tmux saw %q, %v, want %q", c.unset, out, err, c.want)
		}
	}
}

// new-session runs with psmux's warm pool off, whatever the caller's own
// environment says of it, and no other call of tmux is given the variable.
//
// What it costs when this fails: on a Windows PC every agent's session holds
// three idle shells, and the fleet waits for the memory they hold.
func TestOnlyNewSessionRunsWithTheWarmPoolOff(t *testing.T) {
	t.Setenv("PSMUX_NO_WARM", "0")
	prog := fake.Program(t, isolate.TempDir(t), "tmux", fake.PrintEnv("PSMUX_NO_WARM"))
	t.Setenv("SKEIN_TMUX", prog)
	for _, c := range []struct{ call, want string }{{"new-session", "1"}, {"has-session", "0"}} {
		out, err := Exec(context.Background(), []string{"tmux", c.call})
		if err != nil || string(out) != c.want {
			t.Errorf("%s: tmux saw %q, %v, want %q", c.call, out, err, c.want)
		}
	}
}
