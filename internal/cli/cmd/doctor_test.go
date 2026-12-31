package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// doctor reads, and changes nothing: the claude version and whether skein
// has read its list's shape (an untested one is a warning), each home's
// built-in settings with Claude's defaults named, the switcher's accounts by
// label, and the account guard's answer for a start now. A home it cannot
// read makes it end failed; with every reading taken it exits 0.
//
// What it costs when this fails: a person on a new Claude finds out from an
// agent that reads as unknown, not from doctor.
func TestDoctorReportsWhatItReadsAndChangesNothing(t *testing.T) {
	def := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", def)
	isolate.Folders(t)
	settings := filepath.Join(def, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"autoContinueAtUsageLimit": false, "cleanupPeriodDays": 14}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(settings)
	t.Setenv("SKEIN_CSWAP_DIR", "../../adapters/account/cswap/testdata/cswap")

	out, code := capture(t, func() int { return Doctor(DoctorOptions{JSON: true}) })
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	var r DoctorReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Claude.Version != "2.1.304" || !r.Claude.Tested || len(r.Homes) != 1 || r.Homes[0].Label != "default" || r.Homes[0].Account != "work" {
		t.Errorf("%+v", r)
	}
	if !r.Cswap.Present || r.Cswap.Active != "work" || strings.Contains(strings.Join(r.Cswap.Accounts, " "), "@") {
		t.Errorf("cswap: %+v", r.Cswap)
	}
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "autoContinueAtUsageLimit is off") || r.Guard.Account != "on" || r.Guard.Verdict == "" {
		t.Errorf("warnings %v, guard %+v", r.Warnings, r.Guard)
	}
	if after, _ := os.ReadFile(settings); string(after) != string(before) {
		t.Error("doctor wrote a setting")
	}

	t.Setenv("FAKE_CLAUDE_VERSION", "2.9.0")
	if err := os.MkdirAll(envDirs(t).Config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDirs(t).Config, "machine.toml"), []byte("[accounts]\nhomes = [{ label = \"spare\", dir = '"+filepath.Join(def, "gone")+"' }]\n[guards]\naccount = false\n[engine]\nworker_gc = 50\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int { return Doctor(DoctorOptions{}) })
	if code != ending.Code(ending.Failed) {
		t.Errorf("a lost home: exit %d", code)
	}
	says(t, "doctor", out, "2.9.0", "untested", "spare", "not read", "at Claude's default", "account guard",
		"machine.toml:6: engine.worker_gc does nothing any more")
	if strings.Contains(out, filepath.Join(def, "gone")) {
		t.Errorf("doctor printed a lost home's path:\n%s", out)
	}
}

// doctor names each roster agent whose folder the home it starts
// in has not trusted, and only those.
//
// What it costs when this fails: a fleet starts into trust dialogs nobody
// was told to answer, found one agent at a time.
func TestDoctorNamesAnUntrustedAgentFolder(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	hub, builder := p.worktree(t, "hub"), p.worktree(t, "builder")
	var asked []string
	swap(t, &untrustedIn, func(_ context.Context, _ spec.Git, _ []claude.Home, _, dir string) string {
		asked = append(asked, dir)
		if dir == builder {
			return "/box/acme/agents/builder"
		}
		return ""
	})
	r := ReadDoctor(context.Background(), time.Now, p.file)
	w := strings.Join(r.Warnings, "\n")
	if !strings.Contains(w, "builder: Claude in default has not trusted /box/acme/agents/builder, so a start sits at its trust dialog") || strings.Contains(w, "hub: Claude") {
		t.Errorf("warnings:\n%s", w)
	}
	if !slices.Contains(asked, hub) || !slices.Contains(asked, builder) {
		t.Errorf("asked about %v, want %s and %s", asked, hub, builder)
	}
}

// doctor names, per agent, the brief version that
// met a hook of another, when, and the fix: a newer binary restarts the agent
// fresh, an older one is replaced. An agent that never met one is not named,
// and doctor writes nothing.
//
// What it costs when this fails: a mismatch is recorded in the spool and no
// one is told, so a host half updated runs on briefs its hooks misread.
func TestDoctorNamesAContractMismatchPerAgentWithItsFix(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	at := time.Now().Add(-time.Hour).UTC()
	for _, e := range []event.Event{
		{Agent: "hub", Data: map[string]any{"brief": "1", "binary": "2"}, TS: at.Add(-time.Minute)},
		{Agent: "hub", Data: map[string]any{"brief": "1", "binary": "3"}, TS: at}, // the latest wins
		{Agent: "builder", Data: map[string]any{"brief": "3", "binary": "2"}, TS: at},
	} {
		e.Project, e.Kind, e.Src = "acme", event.ContractMismatch, "hook"
		if err := book.Append(envDirs(t), e); err != nil {
			t.Fatal(err)
		}
	}
	r := ReadDoctor(context.Background(), time.Now, p.file)
	if len(r.Contract) != 2 {
		t.Fatalf("contract: %+v", r.Contract)
	}
	b, h := r.Contract[0], r.Contract[1]
	if b.Agent != "builder" || b.Brief != "3" || b.Binary != "2" || b.Fix != "the binary is older: make install" {
		t.Errorf("builder: %+v", b)
	}
	if h.Agent != "hub" || h.Brief != "1" || h.Binary != "3" || h.Fix != "restart hub --fresh to brief it again" || !h.At.Equal(at) {
		t.Errorf("hub: %+v", h)
	}
	out, _ := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
	says(t, "doctor", out, "contract: hub was briefed at version 1 and its hook is version 3", "restart hub --fresh")
	out, _ = capture(t, func() int { return Doctor(DoctorOptions{File: p.file, JSON: true}) })
	says(t, "doctor --json", out, `"contract"`, `"fix": "the binary is older: make install"`)
}

// plan and doctor each print one warning naming [notify] when
// machine.toml sets no ntfy, and none once it does.
//
// What it costs when this fails: every notice to the operator fails with an
// error on an event nobody reads, a dialog blocked for a quarter of an hour
// among them.
func TestPlanAndDoctorWarnWhenMachineTomlHasNoNotify(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	mt := filepath.Join(envDirs(t).Config, "machine.toml")
	if err := os.MkdirAll(filepath.Dir(mt), 0o700); err != nil {
		t.Fatal(err)
	}
	const warn = "machine.toml has no [notify] ntfy"
	for _, c := range []struct {
		toml string
		want int
	}{{"cap = 4\n", 1}, {"cap = 4\n[notify]\nntfy = \"https://box.example.com/skein\"\n", 0}} {
		if err := os.WriteFile(mt, []byte(c.toml), 0o600); err != nil {
			t.Fatal(err)
		}
		plan, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
		doc, _ := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
		if n := strings.Count(plan, warn); n != c.want {
			t.Errorf("plan with %q says it %d times, want %d:\n%s", c.toml, n, c.want, plan)
		}
		if n := strings.Count(doc, warn); n != c.want {
			t.Errorf("doctor with %q says it %d times, want %d:\n%s", c.toml, n, c.want, doc)
		}
	}
}

// plan and doctor each say once that nothing is sent where machine.toml
// sets [notify] ntfy and skein.toml has no [[notify.route]], and nothing
// once the roster has a route.
//
// What it costs when this fails: a person who set a channel waits for
// notices that no route sends, and nothing says why.
func TestPlanAndDoctorSayNothingIsSentWithNoRoute(t *testing.T) { //nolint:paralleltest // newProject sets the environment
	const warn = "skein.toml has no [[notify.route]], so nothing is sent"
	route := "\n[[notify.route]]\nkinds = [\"ask\"]\nto = \"operator\"\nchannels = [\"push\"]\n"
	for _, c := range []struct {
		name, roster string
		want         int
	}{{"no route", fmt.Sprintf(twoAgents, 2), 1}, {"a route", fmt.Sprintf(twoAgents, 2) + route, 0}} {
		p := newProject(t, c.roster)
		mt := filepath.Join(envDirs(t).Config, "machine.toml") // newProject's
		if err := os.MkdirAll(filepath.Dir(mt), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mt, []byte("cap = 4\n[notify]\nntfy = \"https://box.example.com/skein\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		plan, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
		doc, _ := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
		if n := strings.Count(plan, warn); n != c.want {
			t.Errorf("plan with %s says it %d times, want %d:\n%s", c.name, n, c.want, plan)
		}
		if n := strings.Count(doc, warn); n != c.want {
			t.Errorf("doctor with %s says it %d times, want %d:\n%s", c.name, n, c.want, doc)
		}
	}
}

// plan says, before anything starts, which of its starts would sit
// at Claude's trust dialog, and only those. Trust is once per clone, and a
// person's: the line says so.
//
// What it costs when this fails: a first start stops at a dialog nobody was
// told of until its watch raises it, and the lead may not answer it.
func TestPlanNamesAStartThatWouldSitAtTheTrustDialog(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	builder := p.worktree(t, "builder")
	swap(t, &untrustedIn, func(_ context.Context, _ spec.Git, _ []claude.Home, _, dir string) string {
		if dir == builder {
			return "/box/acme/agents/builder"
		}
		return ""
	})
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "plan", out, "builder: the runtime in default has not trusted /box/acme/agents/builder", "this start sits at its trust dialog", "the start trusts it first", "once per clone")
	if strings.Contains(out, "hub: Claude") {
		t.Errorf("plan named a trusted folder:\n%s", out)
	}

	// trust_folders = false: the apply writes no trust, and the plan says the
	// dialog is a person's
	roster, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.file, []byte(strings.Replace(string(roster), "cap = 2\n", "cap = 2\ntrust_folders = false\n", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "plan with trust_folders off", out, "builder: the runtime in default has not trusted /box/acme/agents/builder", plan.NoTrustLine)
	if strings.Contains(out, "the start trusts it first") {
		t.Errorf("plan with trust_folders off promises a trust write:\n%s", out)
	}
}

// bypassRoster is twoAgents with bypassPermissions as the default mode: hub
// runs in it, and builder, whose kind sets a mode of its own, does not.
func bypassRoster() string {
	return strings.Replace(strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1), "[agents]", "[runtime.claude]\npermission_mode = \"bypassPermissions\"\n\n[agents]", 1)
}

// plan says, before anything starts, which of its starts would sit
// at Claude's acceptance dialog, and what a start does about it: it records it
// once per home on a Claude whose key skein has read, and says it does not on
// another. A home that has accepted, and a roster not in bypass mode, are not
// named. A plan writes nothing.
//
// What it costs when this fails: a first start in bypass mode stops at a
// dialog nobody was told of, or a version skein cannot write for is passed
// over in silence.
func TestPlanNamesAStartThatWouldSitAtTheAcceptanceDialog(t *testing.T) {
	p := newProject(t, bypassRoster())
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "" })
	global := filepath.Join(p.claude, ".claude.json")
	before, err := os.ReadFile(global)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.312")
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "plan", out, "hub: the runtime in default has not accepted bypassPermissions",
		"this start sits at its acceptance dialog until it does: the start records it first (once per home)")
	if strings.Contains(out, "builder: the runtime in default has not accepted") {
		t.Errorf("plan named a start that is not in bypass mode:\n%s", out)
	}
	if after, err := os.ReadFile(global); err != nil || string(after) != string(before) {
		t.Errorf("a plan wrote Claude's state file: %v\n%s", err, after)
	}

	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.400")
	out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "plan on an untested version", out, "the start does not record it, since Claude 2.1.400 is not a version whose acceptance key skein has read (2.1.312)")
	if strings.Contains(out, "records it first") {
		t.Errorf("an untested version promised a write:\n%s", out)
	}

	if err := os.WriteFile(global, []byte(`{"bypassPermissionsModeAccepted": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); strings.Contains(out, "acceptance dialog") {
		t.Errorf("plan named a home that has accepted:\n%s", out)
	}
	_ = os.Remove(global)
	if err := os.WriteFile(filepath.Join(p.claude, "settings.json"), []byte(`{"skipDangerousModePermissionPrompt": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); strings.Contains(out, "acceptance dialog") {
		t.Errorf("plan named a home whose settings accept:\n%s", out)
	}

	q := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	q.worktree(t, "hub")
	if out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: q.file}) }); strings.Contains(out, "acceptance dialog") {
		t.Errorf("plan named a roster not in bypass mode:\n%s", out)
	}
}

// up records the acceptance once for a home, after the plan has
// said so, and writes nothing else of Claude's file; the next plan names no
// acceptance, and a dry run before it wrote nothing. On a Claude whose key is
// not read it writes nothing and still starts.
//
// What it costs when this fails: the first pane of a night still waits on a
// person, or skein rewrites a file Claude's live sessions keep.
func TestUpApplyRecordsTheAcceptanceOnceAndASecondPlanNamesNone(t *testing.T) {
	p := newProject(t, bypassRoster())
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "" })
	global := filepath.Join(p.claude, ".claude.json")
	if err := os.WriteFile(global, []byte(`{"numStartups": 7}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.400")
	dryRun(t, false)
	capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if b, _ := os.ReadFile(global); strings.Contains(string(b), "bypassPermissionsModeAccepted") { //nolint:errcheck // the test's own file
		t.Fatalf("an untested version recorded the acceptance:\n%s", b)
	}

	// a dry run first: it names the write and makes none
	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.312")
	dryRun(t, true)
	q := newProject(t, bypassRoster())
	q.worktree(t, "hub")
	if err := os.WriteFile(filepath.Join(q.claude, ".claude.json"), []byte(`{"numStartups": 7}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: q.file}) })
	says(t, "dry up", out, "the start records it first")
	if b, _ := os.ReadFile(filepath.Join(q.claude, ".claude.json")); string(b) != `{"numStartups": 7}` { //nolint:errcheck // the test's own file
		t.Fatalf("a dry run wrote:\n%s", b)
	}
	dryRun(t, false)
	capture(t, func() int { return Up(envDirs(t), PlanOptions{File: q.file}) })
	b, _ := os.ReadFile(filepath.Join(q.claude, ".claude.json")) //nolint:errcheck // the test's own file
	if !strings.Contains(string(b), `"numStartups": 7`) || !strings.Contains(string(b), `"bypassPermissionsModeAccepted": true`) {
		t.Fatalf("up did not record the acceptance beside the other keys:\n%s", b)
	}
	dryRun(t, true)
	if out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: q.file}) }); strings.Contains(out, "acceptance dialog") {
		t.Errorf("a second plan named the acceptance again:\n%s", out)
	}
}

// doctor names each roster agent in bypass mode whose home has not
// accepted, with what does about it for the Claude it found, and not
// an agent that is not in that mode.
//
// What it costs when this fails: a fleet starts into acceptance dialogs
// nobody was told to answer.
func TestDoctorNamesAnAgentWhoseHomeHasNotAcceptedBypassMode(t *testing.T) {
	p := newProject(t, bypassRoster())
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "" })
	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.312")
	w := strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	if !strings.Contains(w, "hub: the runtime in default has not accepted bypassPermissions, so a start sits at its acceptance dialog: the start records it first") ||
		strings.Contains(w, "builder: the runtime in default has not accepted") {
		t.Errorf("warnings:\n%s", w)
	}
	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.400")
	w = strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	if !strings.Contains(w, "hub: the runtime in default has not accepted bypassPermissions, so a start sits at its acceptance dialog: the start does not record it, since Claude 2.1.400 is not a version") {
		t.Errorf("warnings on an untested version:\n%s", w)
	}
	q := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	q.worktree(t, "hub")
	if w := strings.Join(ReadDoctor(context.Background(), time.Now, q.file).Warnings, "\n"); strings.Contains(w, "acceptance dialog") {
		t.Errorf("doctor named a roster not in bypass mode:\n%s", w)
	}
}

// A dry run over a home whose .claude.json holds null says
// the start is refused, for the trust and for the acceptance, as the start itself is,
// and neither promises a write nor changes the file.
//
// What it costs when this fails: the plan says "trusts it first" and "records
// it first", and the start exits 1 on the same file.
func TestADryUpOverAHomeHoldingNullSaysTheApplyRefuses(t *testing.T) {
	p := newProject(t, bypassRoster())
	p.worktree(t, "hub")
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "/box/acme" })
	global := filepath.Join(p.claude, ".claude.json")
	if err := os.WriteFile(global, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.312")
	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "dry up", out, "has not trusted /box/acme", "this start is refused, since", "holds null", "has not accepted bypassPermissions")
	if strings.Contains(out, "trusts it first") || strings.Contains(out, "records it first") {
		t.Errorf("the plan promised a write over a null file:\n%s", out)
	}
	if b, _ := os.ReadFile(global); string(b) != "null" { //nolint:errcheck // the test's own file
		t.Errorf("a dry run wrote:\n%s", b)
	}
}

// Claude 2.1.312, whose session list skein read live, is a tested
// version: doctor reads it as tested and gives no version warning, and a
// version past it still gets one.
//
// What it costs when this fails: every doctor run on the Claude both
// machines run says the list is untested, and the warning that matters on
// the next release is lost in it.
func TestDoctorGivesNoVersionNoteOnARead2_1_312(t *testing.T) {
	isolatedDirs(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("SKEIN_CSWAP_DIR", "../../adapters/account/cswap/testdata/cswap")
	for v, tested := range map[string]bool{"2.1.312": true, "2.1.313": false} {
		t.Setenv("FAKE_CLAUDE_VERSION", v)
		out, _ := capture(t, func() int { return Doctor(DoctorOptions{JSON: true}) })
		var r DoctorReport
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%s: %v\n%s", v, err, out)
		}
		warned := strings.Contains(strings.Join(r.Warnings, "\n"), "is a version skein has not read the session list of")
		if r.Claude.Version != v || r.Claude.Tested != tested || warned == tested {
			t.Errorf("%s: version %q tested %v, warned %v:\n%s", v, r.Claude.Version, r.Claude.Tested, warned, strings.Join(r.Warnings, "\n"))
		}
	}
}

// Doctor says each database's size and growth on its disk lines and warns
// of one growing past [disk] store_growth, 1G a day unset; the report says
// them in one line; and where the Engine can't be read both say the sizes
// unread on the line, never 0, and doctor does not fail for it.
//
// What it costs when this fails: a database filling the disk is never
// warned of, or a machine with no Engine up has a red doctor.
func TestDoctorAndTheReportSayTheDatabasesGrowth(t *testing.T) { //nolint:paralleltest // serial: it sets the binary's wiring
	was := EngineSizes
	t.Cleanup(func() { EngineSizes = was })
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	day := spec.SizeDay(now)
	var asked time.Time
	EngineSizes = func(string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
		return func(_ context.Context, since time.Time) ([]spec.DatabaseSize, error) {
			asked = since
			return []spec.DatabaseSize{
				{Machine: "box", Database: "fleet-acme", Day: day.AddDate(0, 0, -1), MeasuredAt: day, Bytes: 1 << 30},
				{Machine: "box", Database: "fleet-acme", Day: day, MeasuredAt: day, Bytes: 3 << 30},
			}, nil
		}
	}
	var r DoctorReport
	lines := doctorSizes(d, &r)
	if want := []string{"database fleet-acme: 3.0 GiB, +2.0 GiB a day over 1 day"}; !slices.Equal(lines, want) {
		t.Errorf("doctor's lines %q, want %q", lines, want)
	}
	if want := []string{"database fleet-acme grows 2.0 GiB a day, past 1.0 GiB ([disk] store_growth)"}; !slices.Equal(r.Warnings, want) || len(r.Unread) != 0 {
		t.Errorf("warnings %q, unread %q, want %q and none", r.Warnings, r.Unread, want)
	}
	if got, want := reportSizes(d, now), "databases: 3.0 GiB, +2.0 GiB a day, the most fleet-acme (+2.0 GiB)"; got != want || !asked.Equal(now.AddDate(0, 0, -7)) {
		t.Errorf("report %q from %s, want %q from a week back", got, asked, want)
	}
	EngineSizes = func(string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
		return func(context.Context, time.Time) ([]spec.DatabaseSize, error) { return nil, spec.ErrEngineDown }
	}
	r = DoctorReport{}
	lines = doctorSizes(d, &r)
	if len(lines) != 1 || lines[0] != sizesUnread(spec.ErrEngineDown) || reportSizes(d, now) != lines[0] || len(r.Unread)+len(r.Warnings) != 0 {
		t.Errorf("Engine down: %q, %q, %+v", lines, reportSizes(d, now), r)
	}
}

// A folder machine.toml's [disk] watch lists is sized on doctor's disk lines,
// where the Engine's sizes are unread too.
//
// What it costs when this fails: a folder filling the disk is named nowhere,
// though the machine's file says to watch it.
func TestDoctorSizesTheFoldersDiskWatchLists(t *testing.T) { //nolint:paralleltest // serial: it sets the binary's wiring
	was := EngineSizes
	t.Cleanup(func() { EngineSizes = was })
	EngineSizes = nil
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	planted := isolate.TempDir(t)
	if err := os.WriteFile(filepath.Join(planted, "a"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d.Config, "machine.toml"), []byte("[disk]\nwatch = ['"+planted+"']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := doctorSizes(d, &DoctorReport{})
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "watch "+planted+": ") || !strings.Contains(lines[0], " at "+planted) {
		t.Errorf("doctor's lines %q, want the planted folder sized first", lines)
	}
}

// doctor names each running agent a switch of account left with no Remote
// Control link, with why: one skein is still trying, and one it gave up on,
// with the line a person types. An agent with nothing to say is not named.
//
// What it costs when this fails: a person who asks doctor why an agent is
// not on their phone is told nothing is wrong.
func TestDoctorNamesARemoteLinkASwitchLeftUnmade(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.session(t, map[string]string{"builder": "idle", "hub": "idle"})
	for i, agent := range []string{"builder", "hub"} {
		if err := writeLaunched(t.Context(), envDirs(t), "acme", agent, "11111111-1111-4111-8111-11111111111"+fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	add := func(agent, action, account, reason string) {
		t.Helper()
		if err := ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: agent, Action: action, Account: account, Reason: reason}); err != nil {
			t.Fatal(err)
		}
	}
	for _, agent := range []string{"builder", "hub"} {
		add(agent, ledger.Started, "first", "declared, not running")
	}
	add("hub", ledger.Unlinked, "second", "no link was seen")
	for range plan.MaxRelinks {
		add("builder", ledger.Unlinked, "second", "its launcher cannot type into a session")
	}
	w := strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	for _, want := range []string{
		"hub: not on Remote Control since its account moved to second (no link was seen); skein tries again while it is idle",
		"builder: not on Remote Control since its account moved to second (its launcher cannot type into a session): type /remote-control in its session",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("want %q in:\n%s", want, w)
		}
	}
}

type schemasStub struct{ err error }

func (s schemasStub) DatabaseSchemas(context.Context) ([]spec.HeldSchema, error) {
	return []spec.HeldSchema{{Database: "fleet-acme", Open: true, Schema: spec.DatabaseSchema{Version: 5, Tables: 31}}}, s.err
}

// Doctor's disk lines say each database's record version, tables and views,
// and where the Engine can't be read, or none is wired, that they are
// unread and why.
//
// What it costs when this fails: a person can't tell which layout a
// database has, or an Engine that is down reads as no database at all.
func TestDoctorSaysEachDatabasesRecordVersion(t *testing.T) { //nolint:paralleltest // serial: it sets the binary's wiring
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	said := func(read func(string) spec.DatabaseSchemasReader, want string) {
		t.Helper()
		swap(t, &EngineSchemas, read)
		var r DoctorReport
		if readDisk(d, "", "", &r); !slices.Contains(r.Disk, want) {
			t.Errorf("doctor's disk lines %q, want %q among them", r.Disk, want)
		}
	}
	reads := func(err error) func(string) spec.DatabaseSchemasReader {
		return func(string) spec.DatabaseSchemasReader { return schemasStub{err} }
	}
	said(reads(nil), "database fleet-acme: record version 5, 31 tables, 0 views")
	said(reads(spec.ErrEngineDown), "databases: record versions unread: "+spec.ErrEngineDown.Error())
	said(nil, "databases: record versions unread: "+errNoEngineHere.Error())
}
