package tmux

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// tmux answers the launcher interface (R8).
var _ spec.Launcher = (*Launcher)(nil)

// recorder is a Runner that keeps every command and answers with out.
type recorder struct {
	ran []string
	out []byte
	err error
}

func (r *recorder) run(_ context.Context, argv []string) ([]byte, error) {
	r.ran = append(r.ran, argvLine(argv))
	if len(argv) > 3 && argv[1] == "list-panes" && strings.HasPrefix(argv[3], "=skein-probe-") && r.err == nil {
		return []byte("1 7\n"), nil // the probe's pane, as tmux reports it
	}
	return r.out, r.err
}

// started are ran without the first start's probe, which comes first.
func started(t *testing.T, ran []string) []string {
	t.Helper()
	var out []string
	for i, c := range ran {
		if strings.Contains(c, "skein-probe-") {
			if i > 4 {
				t.Errorf("the probe ran after the start: %s", c)
			}
			continue
		}
		out = append(out, c)
	}
	return out
}

type exit int

func (e exit) Error() string { return "exit status" }
func (e exit) ExitCode() int { return int(e) }

var cmd = spec.Command{Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--", "Pick up your next ticket."},
	Dir: "/w/builder-2", Env: map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"}}

// tmux runs the runtime's command line as it is, in its folder with its
// environment, and labels the session; a target is always exact.
func TestTmuxHostsTheCommandAndLabelsIt(t *testing.T) {
	ctx := context.Background()
	r := &recorder{}
	tm := &Launcher{Run: r.run}
	h, err := tm.Start(ctx, "acme", "builder-2", cmd)
	if err != nil || h.Key != "acme_builder-2" || h.Launcher != "tmux" || h.Version != spec.HandleVersion {
		t.Fatalf("%+v %v", h, err)
	}
	if err := tm.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"tmux new-session -d -s acme_builder-2 -c /w/builder-2 -e SKEIN_AGENT=builder-2 -e SKEIN_PROJECT=acme -- env -u SKEIN_ENGINE_FLEET -u SKEIN_WATCH_UNIT -u CLAUDE_CONFIG_DIR sh -c 'umask g-w,o-w; exec \"$@\"' sh claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110 -- 'Pick up your next ticket.'",
		"tmux set-option -t '=acme_builder-2:' @skein-project acme",
		"tmux set-option -t '=acme_builder-2:' @skein-agent builder-2",
		"tmux set-option -t '=acme_builder-2:' remain-on-exit on",
		"tmux has-session -t '=acme_builder-2'",
		"tmux kill-session -t '=acme_builder-2'",
	}
	if got := started(t, r.ran); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("ran:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	r = &recorder{err: exit(1)}
	if err := (&Launcher{Run: r.run}).Close(ctx, h, 0); err != nil || len(r.ran) != 1 {
		t.Errorf("closing a closed session: %v, ran %v", err, r.ran)
	}
}

// T-21, two projects: acme's web-hub and acme-web's hub are two sessions,
// acme_web-hub and acme-web_hub, and each project lists only its own, by
// label. A session named like the project's with no label is not skein's.
// It fails against the scaffold, which named both acme-web-hub.
func TestTwoProjectsNeverListEachOthersSessions(t *testing.T) {
	if spec.SessionName("acme", "web-hub") == spec.SessionName("acme-web", "hub") {
		t.Fatal("two projects' agents share a session name")
	}
	r := &recorder{out: []byte("acme_web-hub\tacme\tweb-hub\nacme-web_hub\tacme-web\thub\nacme_notes\t\t\nacme_x\tacme\t\n")}
	tm := &Launcher{Run: r.run}
	for project, want := range map[string]string{"acme": "web-hub", "acme-web": "hub"} {
		hs, err := tm.List(context.Background(), project)
		if err != nil || len(hs) != 1 || hs[0].Agent != want {
			t.Errorf("%s lists %+v, %v", project, hs, err)
		}
	}
}

// psmux v3.4.0 prints a session with no label as its name alone, and one
// with only its project as two fields, where tmux prints the empty fields'
// tabs. Neither is skein's: List and ListAll leave both out and keep the
// labelled session beside them, and neither is an error.
//
// What it costs when this fails: on a Windows PC a person's own session
// beside the fleet's makes every listing fail, so nothing starts; or it is
// counted as an agent, and closed as one.
func TestAListingWithoutItsEmptyFieldsIsStillRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &recorder{out: []byte("scratch\nacme_hub\tacme\thub\nacme_half\tacme\n")}
	tm := &Launcher{Run: r.run}
	hs, err := tm.List(ctx, "acme")
	if err != nil || len(hs) != 1 || hs[0].Key != "acme_hub" || hs[0].Agent != "hub" {
		t.Errorf("list: %+v, %v", hs, err)
	}
	all, err := tm.ListAll(ctx)
	if err != nil || len(all) != 1 || all[0].Project != "acme" || all[0].Handle.Key != "acme_hub" {
		t.Errorf("list all: %+v, %v", all, err)
	}
	outs, err := tm.Outside(ctx, "acme")
	if err != nil || len(outs) != 2 || outs[0].Key != "scratch" || outs[1].Key != "acme_half" {
		t.Errorf("outside: %+v, %v", outs, err)
	}
	// only unlabelled sessions, as a PC whose fleet is down lists them
	r.out = []byte("scratch\n")
	if hs, err := tm.List(ctx, "acme"); err != nil || len(hs) != 0 {
		t.Errorf("list of one unlabelled session: %+v, %v", hs, err)
	}
	if all, err := tm.ListAll(ctx); err != nil || len(all) != 0 {
		t.Errorf("list all of one unlabelled session: %+v, %v", all, err)
	}
}

// The pane says how a session ended: held while its process runs, gone with
// its exit status once remain-on-exit kept it, gone when tmux has no such
// session, and unread when tmux could not be asked, never gone. The lines
// are tmux's own and psmux v3.4.0's, which prints "0 0" for a live pane and
// "1 0" for any dead one: a marked session's 0 is unread, and its 3 is a 3.
//
// What it costs when this fails: a crash reads as a clean end, or a session
// that runs reads as gone and is started twice.
func TestTmuxStateReadsThePane(t *testing.T) {
	ctx := context.Background()
	h := spec.NewHandle("tmux", "hub", "acme_hub", nil)
	rows := []struct {
		out  string
		err  error
		want spec.Hold
		exit int // -1: unread
	}{
		{"0 \n", nil, spec.HoldHeld, -1},
		{"0  \n", nil, spec.HoldHeld, -1},
		{"0 0 unread\n", nil, spec.HoldHeld, -1},
		{"1 137\n", nil, spec.HoldGone, 137},
		{"1 0 \n", nil, spec.HoldGone, 0},
		{"1 0 unread\n", nil, spec.HoldGone, -1},
		{"1 3 unread\n", nil, spec.HoldGone, 3},
		{"1  unread\n", nil, spec.HoldGone, -1},
		{"1 \n", nil, spec.HoldGone, -1},
		{"", exit(1), spec.HoldGone, -1},
		{"", errors.New("tmux: command not found"), spec.HoldUnread, -1},
	}
	for _, c := range rows {
		r := &recorder{out: []byte(c.out), err: c.err}
		got, _, _ := (&Launcher{Run: r.run}).State(ctx, h)
		if got.Is != c.want || (c.exit < 0) != (got.Exit == nil) || (got.Exit != nil && *got.Exit != c.exit) {
			t.Errorf("%q %v: %+v, want %v exit %d", c.out, c.err, got, c.want, c.exit)
		}
		if want := "tmux list-panes -t '=acme_hub:' -F '#{pane_dead} #{pane_dead_status} #{@skein-exit}'"; len(r.ran) != 1 || r.ran[0] != want {
			t.Errorf("%q: State ran %q, want only %q", c.out, r.ran, want)
		}
	}
	r := &recorder{err: &ExitError{Status: 1, Stderr: "no server running on /tmp/tmux-501/default\n"}}
	if hs, err := (&Launcher{Run: r.run}).List(ctx, "acme"); err != nil || hs != nil {
		t.Errorf("no tmux server should be no sessions: %v %v", hs, err)
	}
}
