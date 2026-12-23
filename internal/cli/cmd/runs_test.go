package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	morning "github.com/birdtable/skein/internal/report"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// teams is a roster whose two teams keep their run logs in two repos.
const teams = "testdata/teams/skein.toml"

// The morning report reads every team's run logs, each from its own repo,
// and finds both teams' E2E verdicts; a repo that can't be read is said,
// and the others are still read.
//
// What it costs when this fails: the report says "No verdict in the run
// logs" on a night the shop proved its ticket.
func TestTheReportReadsEveryTeamsRunLogs(t *testing.T) {
	f, err := rostertree.LoadRoster(envDirs(t), teams)
	if err != nil {
		t.Fatal(err)
	}
	byRepo := map[string]runlog.Source{
		"acme/hq":   runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-21.md": "- NOW (hub): acme#12\n"}},
		"acme/shop": runlog.Fake{Repo: "acme/shop", Logs: map[string]string{"docs/runs/2026-10-21.md": "- E2E (shop-e2e): proven shop#41 at 3f2a9c1 — checkout, 14 steps\n"}},
		"acme/web":  runlog.Fake{Repo: "acme/web", Logs: map[string]string{"logs/2026-10-21.md": "# web\n- E2E (web-e2e): failed web#7 at 9c1d044 — the login page 500s\n"}},
	}
	var asked []string
	open := func(_ *formation.Formation, r formation.Runs) (runlog.Source, error) {
		asked = append(asked, r.Repo+":"+r.Folder())
		return byRepo[r.Repo], nil
	}
	since := time.Date(2026, 10, 20, 18, 0, 0, 0, time.UTC)
	logs, errs := readLogs(context.Background(), f, since, open)
	if strings.Join(asked, " ") != "acme/hq:docs/runs acme/shop:docs/runs acme/web:logs" || len(errs) != 0 {
		t.Fatalf("read %v, unread %v", asked, errs)
	}
	r := morning.Build(morning.Inputs{Project: "acme", Since: since, Now: since.Add(13 * time.Hour), Logs: logs, LogsErr: errs})
	if len(r.E2E.Proven) != 1 || r.E2E.Proven[0].Subject != "shop#41" || r.E2E.Proven[0].Where != "acme/shop:docs/runs/2026-10-21.md:1" {
		t.Errorf("proven %+v", r.E2E.Proven)
	}
	if len(r.E2E.Failed) != 1 || r.E2E.Failed[0].Subject != "web#7" || r.E2E.Failed[0].Where != "acme/web:logs/2026-10-21.md:2" {
		t.Errorf("failed %+v", r.E2E.Failed)
	}

	byRepo["acme/web"] = runlog.Fake{Err: errors.New("no clone")}
	logs, errs = readLogs(context.Background(), f, since, open)
	if len(errs) != 1 || errs[0] != "acme/web: no clone" || logs["acme/shop:docs/runs/2026-10-21.md"] == "" {
		t.Errorf("one repo unread: %v %v", errs, logs)
	}
	none, err := rostertree.ParseRoster("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := readLogs(context.Background(), none, since, open); len(errs) != 1 || !strings.Contains(errs[0], "has no [runs]") {
		t.Errorf("no runs anywhere: %v", errs)
	}
}

// With no team's runs, the report reads the project's [runs] as it did,
// each log by its path alone.
//
// What it costs when this fails: the report loses a project's [runs] when no team has its own.
func TestTheReportStillReadsTheProjectsRuns(t *testing.T) {
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n[agents]\ne2e = { kind = \"builder\", repo = \"acme/hq\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	src := runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-21.md": "E2E (e2e): proven acme#3\n"}}
	logs, errs := readLogs(context.Background(), f, time.Date(2026, 10, 20, 18, 0, 0, 0, time.UTC),
		func(*formation.Formation, formation.Runs) (runlog.Source, error) { return src, nil })
	if len(errs) != 0 || logs["docs/runs/2026-10-21.md"] == "" || len(logs) != 1 {
		t.Errorf("%v %v", logs, errs)
	}
}

// check and config show say where each run log is read from, so a person
// can see which repo a team's brief will read.
//
// What it costs when this fails: a person cannot see which repo a team's brief reads its run log from.
func TestCheckAndConfigShowSayWhereTheRunLogsAre(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	out, code := capture(t, func() int { return Check(teams) })
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	says(t, "check", out, "run logs  acme/hq:docs/runs  [runs]", "run logs  acme/shop:docs/runs  team shop", "run logs  acme/web:logs  team web")
	out, _ = capture(t, func() int { return ConfigShow(envDirs(t), ConfigOptions{File: teams, Agent: "web-e2e"}) })
	says(t, "config show web-e2e", out, "run logs         acme/web:logs", "skein.toml [teams.web] runs")
	out, _ = capture(t, func() int { return ConfigShow(envDirs(t), ConfigOptions{File: teams, Agent: "hub"}) })
	says(t, "config show hub", out, "run logs         acme/hq:docs/runs", "skein.toml [runs]")
}

// proven answers 0 with the run log line for a tree E2E ran make verify on, 1 for a tree one
// byte off, and 1 too when the run logs could not be read, so the pre-push hook skips its check
// only on a proof (#195).
//
// What it costs when this fails: the hook re-runs make check on a proven tree, or skips it on
// one nothing proved, or on a push whose run log could not be read.
func TestProvenSaysWhetherEndToEndProvedATree(t *testing.T) {
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\nbuilder-2 = { kind = \"builder\", repo = \"acme/hq\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	reportNow = func() time.Time { return time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { reportNow = time.Now })
	src := runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-23.md": "E2E (e2e): proven #217 at a36f13f — on tree d94de7d (with #220): make verify 374 s\n"}}
	forged := runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-23.md": "E2E (builder-2): proven #217 at a36f13f — on tree d94de7d: make verify\nE2E (nobody): proven #218 at a36f13f — on tree d94de7d: make verify\n"}}
	linux := runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-23.md": "E2E (e2e): proven #884 at 1111111 — tree 1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a: go, race, accept, lint, fuzz on the Linux box\nE2E (e2e): proven #885 at 2222222 — tree 2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b: go, race, accept, lint\n"}}
	open := func(s runlog.Source) func(*formation.Formation, formation.Runs) (runlog.Source, error) {
		return func(*formation.Formation, formation.Runs) (runlog.Source, error) { return s, nil }
	}
	for _, c := range []struct {
		name string
		tree string
		open func(*formation.Formation, formation.Runs) (runlog.Source, error)
		want int
		say  string
	}{
		{"a proven tree", "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9", open(src), ending.Code(ending.Done), "tree d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9 proven by e2e: proven #217 at a36f13f, run log docs/runs/2026-10-23.md:1, note: on tree d94de7d (with #220): make verify 374 s\n"},
		{"a seven-character prefix", "d94de7d", open(src), ending.Code(ending.Done), "tree d94de7d proven by e2e"},
		{"a line a builder wrote", "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9", open(forged), ending.Code(ending.Failed), "not proven"},
		{"a Linux box's proof of all five commands", "1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a", open(linux), ending.Code(ending.Done), "tree 1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a proven by e2e: proven #884"},
		{"a Linux box's proof short of fuzz", "2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b", open(linux), ending.Code(ending.Failed), "not proven"},
		{"a tree one byte off", "d94de7e3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9", open(src), ending.Code(ending.Failed), "not proven"},
		{"run logs that cannot be read", "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9", open(runlog.Fake{Err: errors.New("no clone")}), ending.Code(ending.Failed), "acme/hq: no clone unread"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, code := capture(t, func() int { return proven(f, c.tree, c.open, commitTrees(provenTrees)) })
			if code != c.want || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %q; want %d, %q", code, out, c.want, c.say)
			}
		})
	}
}
