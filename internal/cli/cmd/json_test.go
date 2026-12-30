package cmd

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// stamps are what changes from run to run in a --json form: a time and a
// config hash, each replaced so the golden holds the shape and the values
// that are the command's.
var stamps = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`"\d{4}-\d{2}-\d{2}T[0-9:.]+(Z|[+-]\d{2}:\d{2})"`), `"<time>"`},
	{regexp.MustCompile(`"[0-9a-f]{12}"`), `"<hash>"`},
}

// stateRoot is the folder skein's own agent folders sit under, which moves
// with each run: as the system spells it with links followed, which a trust
// line names, and as it is set. The followed one comes first, since the set
// one can sit inside it.
func stateRoot(t *testing.T) []string {
	t.Helper()
	s, err := envDirs(t).Scratch("acme", "hub")
	if err != nil {
		t.Fatal(err)
	}
	root := strings.TrimSuffix(s, filepath.FromSlash("/acme/agents/hub/scratch"))
	followed, err := confine.Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	return []string{followed, root}
}

func scrub(out string, paths ...string) string {
	for _, p := range paths {
		out = slashed(out, p, "<tmp>")
	}
	for _, s := range stamps {
		out = s.re.ReplaceAllString(out, s.with)
	}
	return out
}

// jsonForm runs f, which must print one JSON document on stdout and exit
// want, and holds the document to its golden.
func jsonForm(t *testing.T, name string, want int, f func() int, paths ...string) string {
	t.Helper()
	out, code := capture(t, f)
	if code != want {
		t.Errorf("%s: exit %d, want %d\n%s", name, code, want, out)
	}
	if !json.Valid([]byte(out)) {
		t.Errorf("%s is not one JSON document:\n%s", name, out)
	}
	got := scrub(out, paths...)
	golden(t, name, got)
	return got
}

// keptPlan is the plan f, a start's dry run, keeps for its --json answer, and
// f's exit code; the zero plan where it kept none.
func keptPlan(t *testing.T, f func() int) (plan.Plan, int) {
	t.Helper()
	d, code := detailed(t, f)
	p, _ := d.Plan.(plan.Plan)
	return p, code
}

// detailed is what f keeps for its --json answer beside its agents, and f's
// exit code.
func detailed(t *testing.T, f func() int) (ui.Detail, int) {
	t.Helper()
	ui.Detailed.Store(nil)
	was := ui.SwapOutcomes(nil)
	t.Cleanup(func() { ui.Detailed.Store(nil); ui.SwapOutcomes(was) })
	_, code := capture(t, f)
	if d := ui.Detailed.Load(); d != nil {
		return *d, code
	}
	return ui.Detail{}, code
}

// detailForm is jsonForm of what f keeps for its answer.
func detailForm(t *testing.T, name string, want int, f func() int, paths ...string) {
	t.Helper()
	d, code := detailed(t, f)
	jsonForm(t, name, want, func() int { return max(code, printJSON(cmp.Or(d.Plan, d.Diff))) }, paths...)
}

// Every --json form the view's contract and the commands' help promise, as a golden over a
// made-up project: status (and --tree and --others, which add nothing to
// the document), plan, up's dry run, start's plan, job, doctor, version
// and config diff, unread and changed. Each prints one JSON document on
// stdout, or for a start's plan and a diff keeps it for the answer, and exits
// as its human form does.
//
// What it costs when this fails: a script reads a shape that moved, or an
// exit code that says "started" for a start that was queued.
func TestGoldenJSONForms(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	at := time.Date(2026, 10, 21, 7, 30, 0, 0, time.UTC)
	swap(t, &fleetNow, func() time.Time { return at })
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	dryRun(t, true)
	dirs := append(stateRoot(t), p.home, p.claude, p.file)

	status := jsonForm(t, "status.json", 0, func() int { return Status(envDirs(t), StatusOptions{File: p.file, JSON: true}) }, dirs...)
	for _, o := range []StatusOptions{{File: p.file, JSON: true, Tree: true}, {File: p.file, JSON: true, Others: true}} {
		out, code := capture(t, func() int { return Status(envDirs(t), o) })
		if code != 0 || scrub(out, dirs...) != status {
			t.Errorf("status --json with %+v differs from status --json: exit %d\n%s", o, code, out)
		}
	}
	detailForm(t, "plan.json", 0, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }, dirs...)
	detailForm(t, "up-dry-run.json", 0, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }, dirs...)
	detailForm(t, "start-hub.json", 0, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) }, dirs...)
	detailForm(t, "start-builder-dispatch.json", 0, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }, dirs...)
	jsonForm(t, "job.json", 0, func() int { return Job(envDirs(t), JobOptions{JSON: true}) }, dirs...)
	jsonForm(t, "version.json", 0, func() int { return Version("v0.1.0", "6b0dd94", true) })
	detailForm(t, "config-diff-unread.json", ending.Code(ending.NotReady), func() int { return ConfigDiff(envDirs(t), ConfigOptions{File: p.file, Agent: "builder"}) }, dirs...)
	tr, err := rostertree.Load(rostertree.Paths{Roster: p.file})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := tr.Resolve("builder")
	if err := startconfig.Record(t.Context(), envDirs(t), e); err != nil {
		t.Fatal(err)
	}
	detailForm(t, "config-diff-same.json", 0, func() int { return ConfigDiff(envDirs(t), ConfigOptions{File: p.file, Agent: "builder"}) }, dirs...)

	if s := p.starts(); len(s) != 0 {
		t.Errorf("--json started %v", s)
	}
}

// doctor --json's keys are the house's lower camel case, the built-in
// settings among them.
//
// What it costs when this fails: doctor --json keys change case or drop a built-in setting, and a program reading them breaks.
func TestGoldenDoctorJSON(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	out, _ := capture(t, func() int { return Doctor(DoctorOptions{JSON: true}) })
	if !json.Valid([]byte(out)) || strings.Contains(out, `"Key"`) || !strings.Contains(out, `"key": "autoContinueAtUsageLimit"`) {
		t.Errorf("doctor --json:\n%s", out)
	}
}
