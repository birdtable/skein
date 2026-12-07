package doctor

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// at is a time on the made-up day the record is read.
func at(hour int) time.Time { return time.Date(2026, 1, 8, hour, 0, 0, 0, time.UTC) }

// Every linked adapter is a row, a never-called one with no calls; the calls
// the record holds are counted under their linked adapter, as the record
// names them, a sum of several as so many, with the latest failure by its
// time; an adapter only the record met is a
// row too, not linked; and only the launcher and runtime the roster uses
// are named (#2509).
//
// What it costs when this fails: an adapter skein links and never called is
// not seen, so an outside call that should have happened and did not is the
// one doctor cannot show.
func TestEveryLinkedAdapterIsARowWithItsCalls(t *testing.T) {
	t.Parallel()
	linked := []Link{
		{Adapter: "launcher/tmux", Direction: "out, local exec"},
		{Adapter: "launcher/superset", Direction: "out, local exec"},
		{Adapter: "forge/github", Direction: "out, network"},
	}
	linked = append(linked, Link{Adapter: "account/cswap"}, Link{Adapter: "runtime/claude/login"}, Link{Adapter: "runtime/claude/sessions"})
	// as the record names them: a launcher's by its family, the name
	// leading the op
	called := []spec.EventSum{
		{Adapter: "launcher", Op: "tmux.start", Count: 1, Latest: at(1), Outcome: spec.OutcomeOK},
		{Adapter: "launcher", Op: "tmux.close", Count: 1, Latest: at(2), Outcome: spec.OutcomeFailed, Reason: "timeout"},
		{Adapter: "launcher", Op: "tmux.list", Count: 1, Latest: at(3), Outcome: spec.OutcomeOK},
		{Adapter: "launcher", Op: "tmux.close", Count: 2, Latest: at(1), Outcome: spec.OutcomeRefused, Reason: "auth"},
		{Adapter: "notify", Op: "send", Count: 1, Latest: at(4), Outcome: spec.OutcomeOK},
		{Adapter: "account", Op: "reading", Count: 1, Latest: at(4), Outcome: spec.OutcomeOK},
		{Adapter: "runtime", Op: "claude.session_list", Count: 1, Latest: at(4), Outcome: spec.OutcomeOK},
		{Adapter: "runtime", Op: "claude.version", Count: 1, Latest: at(4), Outcome: spec.OutcomeOK},
	}
	rows := Edges(linked, Uses{Launchers: []string{"tmux"}, Runtimes: []string{"claude"}}, called)
	var got []string
	for _, e := range rows {
		got = append(got, strings.Join([]string{e.Adapter, map[bool]string{true: "linked", false: "unlinked"}[e.Linked],
			map[bool]string{true: "named", false: "unnamed"}[e.Named]}, " ")+" "+strconv.Itoa(e.Calls)+" "+strconv.Itoa(e.Failed)+" "+e.LastError)
	}
	want := []string{
		"account/cswap linked named 1 0 ",
		"forge/github linked named 0 0 ",
		"launcher/superset linked unnamed 0 0 ",
		"launcher/tmux linked named 5 3 tmux.close failed timeout at 2026-01-08 02:00Z",
		"notify unlinked named 1 0 ",
		"runtime/claude unlinked named 1 0 ",
		"runtime/claude/login linked named 0 0 ",
		"runtime/claude/sessions linked named 1 0 ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if rows[3].Last == nil || !rows[3].Last.Equal(at(3)) || rows[1].Last != nil {
		t.Errorf("the last calls: tmux %v, forge %v", rows[3].Last, rows[1].Last)
	}
}

// The roster names a launcher's and a runtime's adapters, with those of a
// family named for a launcher; every other adapter is skein's own and named
// everywhere.
//
// What it costs when this fails: Superset's titles read as the roster's on
// a tmux fleet, or git greys out on every machine.
func TestTheRosterNamesOnlyItsLauncherAndRuntime(t *testing.T) {
	t.Parallel()
	u := Uses{Launchers: []string{"tmux"}, Runtimes: []string{"claude"}}
	linked := []string{"tmux", "superset"}
	for adapter, want := range map[string]bool{
		"launcher/tmux": true, "launcher/superset": false, "superset/titles": false,
		"runtime/claude/sessions": true, "runtime/codex": false, "git": true, "forge/github": true,
	} {
		if got := u.Names(adapter, linked); got != want {
			t.Errorf("%s named %v, want %v", adapter, got, want)
		}
	}
}
