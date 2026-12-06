package runlog

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var logs = Fake{Logs: map[string]string{
	"docs/runs/2026-10-20.md": "# Run log\n\n## builder-2\nNOW: an old bare line\nNOW (builder-2): ticket #40 gated at 1a2b3c4\n",
	"docs/runs/2026-10-21.md": "# Run log\n\n## shop-lead\nNOW: queue sorted\n- process: NOW (builder-2): not this one\n- 08:10 NOW (hub): hq#12\n",
	"docs/runs/shop/2026-10-21.md": "## builder-2\n- NOW (builder-2): ticket #41 gated at 3f2a9c1, review asked of shop-lead\n" +
		"E2E (e2e): proven shop#41 at 3f2a9c1 — checkout path, 14 steps\n",
	"docs/runs/shop/2026-10-19.md": "",
}}

// The brief's NOW line is the newest one naming the agent, across every
// log; a bare NOW counts only under the agent's own heading, and a process:
// line never does.
//
// What it costs when this fails: an agent restarts its ticket from a line
// another agent wrote, or from the Steward's note.
func TestTheNewestNamedNowLineIsTheAgents(t *testing.T) {
	files, _ := logs.Files(context.Background())
	l, ok, err := Now(context.Background(), logs, files, "builder-2")
	if err != nil || !ok || l.Text != "NOW (builder-2): ticket #41 gated at 3f2a9c1, review asked of shop-lead" || l.Where() != "docs/runs/shop/2026-10-21.md:2" {
		t.Errorf("%+v %v %v", l, ok, err)
	}
	l, ok, _ = Now(context.Background(), logs, files, "shop-lead")
	if !ok || l.Text != "NOW: queue sorted" {
		t.Errorf("a bare NOW under the agent's heading: %+v", l)
	}
	if _, ok, _ := Now(context.Background(), logs, files, "nobody"); ok {
		t.Error("a line for an agent no log names")
	}
	if l, _, _ := Now(context.Background(), logs, files, "hub"); l.Text != "NOW (hub): hq#12" {
		t.Errorf("a list item with a time: %+v", l)
	}
	if _, _, err := Now(context.Background(), logs, []string{"nope.md"}, "hub"); err == nil {
		t.Error("an unread log was read as no line")
	}
	if n := Newest(files, "docs/runs", "shop"); n != "docs/runs/shop/2026-10-21.md" {
		t.Errorf("the team's log: %s", n)
	}
	if n := Newest(files, "docs/runs/", "core"); n != "docs/runs/2026-10-21.md" {
		t.Errorf("a team with no folder: %s", n)
	}
	if _, err := (Fake{Err: errors.New("x")}).Files(context.Background()); err == nil {
		t.Error("Fake's error")
	}
}

// The E2E convention: a verdict line reads, a later one replaces an
// earlier one for its subject, and prose that mentions E2E is no verdict.
func TestE2EVerdicts(t *testing.T) {
	vs, rejected := Verdicts("E2E (e2e): waiting shop#41 — box busy\n"+
		"- 06:12 E2E (e2e): proven shop#41 at 3f2a9c1 — checkout, 14 steps\n"+
		"**E2E (e2e): failed shop#42 at 9c1d044 -- the cart total is off by the tax**\n"+
		"we asked E2E (e2e) about it\nE2E (e2e): maybe shop#43\n", "docs/runs/shop/2026-10-21.md")
	if len(vs) != 3 || rejected != 1 {
		t.Fatalf("%d rejected (want maybe's 1): %+v", rejected, vs)
	}
	if vs[1].SHA != "3f2a9c1" || vs[1].Note != "checkout, 14 steps" || vs[1].Where != "docs/runs/shop/2026-10-21.md:2" {
		t.Errorf("%+v", vs[1])
	}
	l := Latest(vs)
	if len(l) != 2 || l[0].Verdict != Proven || l[1].Verdict != Failed || l[1].Note != "the cart total is off by the tax**" {
		t.Errorf("%+v", l)
	}
	if v := vsOf("E2E (e2e): proven shop#9.", "a message to hub"); len(v) != 1 || v[0].Subject != "shop#9" || v[0].Where != "a message to hub" {
		t.Errorf("%+v", v)
	}
}

// The NOW scanner never panics on any log.
func FuzzScanNow(f *testing.F) {
	f.Add("## builder-2\nNOW: x\nNOW (builder-2): y")
	f.Fuzz(func(_ *testing.T, s string) { scanNow(s, "f.md", "builder-2") })
}

// A tree is proven when e2e's verdict names it and says make verify ran on it, and not
// when the tree is one byte off, the run was less than make verify, or a later verdict failed it.
//
// What it costs when this fails: the pre-push hook re-runs make check on a tree e2e already
// proved, minutes on a loaded box; or it skips the check on a tree nothing proved.
func TestProvenTree(t *testing.T) {
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	log := strings.Join([]string{
		"E2E (e2e): proven #217 at a36f13f — on tree d94de7d (with #220): make verify 374 s, 33 journeys",
		"E2E (e2e): proven #235 at 8128536 — live on tree 0510853: core.fsmonitor set to a marker",
		"E2E (e2e): proven #238 at 8d42e50 — on tree 0510853: full make parity twice, 0 differences",
		"E2E (e2e): proven #241 at 2222222 — on tree 2e06e36b1c0d9f8a7e6d5c4b3a291807f6e5d4c3: make verify",
		"E2E (e2e): proven #240 at 1111111 — make verify passed",
		`E2E (e2e): proven #250 at 3333333 — on tree 3a3a3a3: no "make verify" in this line`,
		"E2E (e2e): proven #251 at 4444444 — on tree 4b4b4b4: make verify skipped",
		"E2E (e2e): proven #252 at 5555555 — tree 5c5c5c5 and a make verify elsewhere",
		"E2E (e2e): proven #254 at 7777777 — on tree 7e7e7e7: make verify, skipped",
		"E2E (e2e): proven #255 at 8888888 — on tree 8f8f8f8: make verify — failed",
		"E2E (e2e): proven #256 at 9999999 — on tree 9a9a9a9: make verify - not run",
		"E2E (e2e): proven #253 at 6666666 — on tree 6d6d6d6 make verify",
		"E2E (e2e): proven #3450 at abcdef0 — on tree 1f1f1f1: task verify 300 s",
		"E2E (e2e): proven #3451 at abcdef1 — on tree 2f2f2f2: task verify skipped",
		"E2E (e2e): proven #3452 at abcdef2 — on tree 3f3f3f3: task check",
	}, "\n")
	vs := vsOf(log, "docs/runs/2026-10-23.md")
	for _, c := range []struct {
		name, tree string
		want       bool
	}{
		{"the full hash of a proven tree", tree, true},
		{"a tree one byte off", "d94de7e3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9", false},
		{"a tree proven only by a live check", "0510853aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a verdict that names no tree", "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a seven-character prefix", "d94de7d", true},
		{"empty", "", false},
		{"seven characters of the note's longer hash", "2e06e36", true},
		{"six characters", "d94de7", false},
		{"a note that says it has no make verify", "3a3a3a3aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a make verify skipped", "4b4b4b4aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"make verify not right after the tree", "5c5c5c5aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a separator then skipped", "7e7e7e7aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a dash then failed", "8f8f8f8aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a hyphen then not run", "9a9a9a9aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"no colon after the tree", "6d6d6d6aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"task verify, the Taskfile's run (#3450)", "1f1f1f1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", true},
		{"a task verify skipped", "2f2f2f2aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"task check, less than verify", "3f3f3f3aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, ok := ProvenTree(vs, c.tree)
			if ok != c.want {
				t.Fatalf("ProvenTree(%q) = %v, want %v", c.tree, ok, c.want)
			}
			if ok && strings.HasPrefix(c.tree, "d94") && (v.Subject != "#217" || !strings.HasPrefix(v.Where, "docs/runs/2026-10-23.md:")) {
				t.Errorf("proved by %+v", v)
			}
		})
	}
	failed := slices.Concat(vs, vsOf("E2E (e2e): failed #217 at a36f13f — tree d94de7d: race timed out", ""))
	if _, ok := ProvenTree(failed, tree); ok {
		t.Error("a later failed verdict naming the tree still counts as proven")
	}
	// a retake of a failed tree proves nothing: one proof per tree
	again := slices.Concat(failed, vsOf("E2E (e2e): proven #217 at a36f13f — tree d94de7d: make verify, again", ""))
	if _, ok := ProvenTree(again, tree); ok {
		t.Error("a retake of a failed tree counts as a proof")
	}
}

// The lines e2e really wrote on 26 Oct prove their trees: make verify is followed by a
// parenthesis, "on the Mac" or more, and a later "0 failed", "no browser run" or a flake that
// passed on retake is not a refusal. A make verify that did not run, or failed, still is.
//
// What it costs when this fails: the pre-push hook never skips, every push re-runs make check,
// and on a loaded Mac the push times out.
func TestProvenTreeReadsE2EsRealLines(t *testing.T) {
	log := strings.Join([]string{
		"E2E (e2e): proven #383 at 72d62d0 — on tree 3270a471721cdffb9c7abdc1899a276b0788141c: make verify (merged onto main 54baa14, docs/register.md as the union): check-all 12/12, race 0 failed; neither touches the view, so no browser run.",
		"E2E (e2e): proven v0.1.1 at 8fd0166 — on tree 5812c024e12cb60ab5a18805cb38e32f4dbb54d7: make verify (SKEIN_TEST=all, SKEIN_VERIFY=all) on the Mac: check-all 12/12, parity stamp, smoke; race 56 of 57, cli/root's TestNoCommandAsksInAnAgentsSession failed once on the launcher's 10 s answer limit at load 17-19, passed in 3 of 3 retakes and in box-3's race (57/57); full parity 0 of 1388 (Chromium and WebKit); Linux on box-3 (line above). Release run is the hub's.",
		"E2E (e2e): proven #401 at 1000001 — on tree a1a1a1a: make verify on main; no browser run.",
		"E2E (e2e): proven #402 at 1000002 — on tree b2b2b2b: make verify skipped; check-all 12/12.",
		"E2E (e2e): proven #403 at 1000003 — on tree c3c3c3c: make verify (merged onto main) not run; 0 failed.",
		"E2E (e2e): proven #404 at 1000004 — on tree d4d4d4d: make verify failed; race 0 failed.",
		"E2E (e2e): proven #405 at 1000005 — on tree e5e5e5e: make verify (merged onto main): race 2 failed.",
		"E2E (e2e): proven #406 at 1000006 — on tree f6f6f6f: make verify, no run; the rest passed.",
	}, "\n")
	vs := vsOf(log, "docs/runs/2026-10-26.md")
	for _, c := range []struct {
		tree string
		want bool
	}{
		{"3270a471721cdffb9c7abdc1899a276b0788141c", true},
		{"5812c024e12cb60ab5a18805cb38e32f4dbb54d7", true},
		{"a1a1a1a", true},
		{"b2b2b2b", false},
		{"c3c3c3c", false},
		{"d4d4d4d", false},
		{"e5e5e5e", false},
		{"f6f6f6f", false},
	} {
		if _, ok := ProvenTree(vs, c.tree); ok != c.want {
			t.Errorf("ProvenTree(%s) = %v, want %v", c.tree, ok, c.want)
		}
	}
	failed := append(slices.Clone(vs), vsOf("E2E (e2e): failed v0.1.1 at 8fd0166 — tree 5812c024: race timed out", "")...)
	if _, ok := ProvenTree(failed, "5812c024e12cb60ab5a18805cb38e32f4dbb54d7"); ok {
		t.Error("a later failed verdict for the tree still counts as proven")
	}
}

// The Linux box's proof is a verdict line too: "tree <hash>: go, race, accept, lint,
// fuzz" proves the tree, a line short of one of the five commands or saying one was skipped or failed
// does not, and a later failed verdict naming the tree takes the proof back.
//
// What it costs when this fails: a landing runs make check twice on one tree, or a merge of a tree
// the Linux box never proved is let through unchecked.
func TestProvenTreeReadsALinuxBoxsProof(t *testing.T) {
	log := strings.Join([]string{
		"E2E (e2e): proven #884 at 1111111 — tree 1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a: go, race, accept, lint, fuzz on the Linux box",
		"E2E (e2e): proven #885 at 2222222 — tree 2b2b2b2: go, race, accept, lint",
		"E2E (e2e): proven #886 at 3333333 — tree 3c3c3c3: go, race, accept, lint, fuzz skipped",
		"E2E (e2e): proven #887 at 4444444 — tree 4d4d4d4: go, race 2 failed, accept, lint, fuzz",
		"E2E (e2e): proven #888 at 5555555 — tree 5e5e5e5: go race accept lint and fuzz, no timeouts",
		"E2E (e2e): proven #889 at 6666666 — tree 6f6f6f6 go, race, accept, lint, fuzz",
		"E2E (e2e): proven #890 at 7777777 — tree 7a7a7a7 (merged onto main): go, race, accept, lint, fuzz, 0 failed",
	}, "\n")
	vs := vsOf(log, "docs/runs/2026-11-01.md")
	for _, c := range []struct {
		name, tree string
		want       bool
	}{
		{"all five commands", "1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a", true},
		{"a seven-character prefix", "1a1a1a1", true},
		{"one command missing", "2b2b2b2aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"fuzz skipped", "3c3c3c3aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a nonzero failure count", "4d4d4d4aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a no among the commands", "5e5e5e5aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"no colon after the tree", "6f6f6f6aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"a parenthesis and 0 failed", "7a7a7a7aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", true},
		{"a tree one byte off", "1a1a1a2aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, ok := ProvenTree(vs, c.tree); ok != c.want {
				t.Fatalf("ProvenTree(%q) = %v, want %v", c.tree, ok, c.want)
			}
		})
	}
	failed := slices.Concat(vs, vsOf("E2E (e2e): failed #884 at 1111111 — tree 1a1a1a1: race timed out", ""))
	if _, ok := ProvenTree(failed, "1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a"); ok {
		t.Error("a later failed verdict naming the tree still counts as proven")
	}
}

// fakeGit is a clone's default branch a test holds: its files, when it
// last fetched, and what its fetch and its listing return.
type fakeGit struct {
	files    map[string]string
	last     time.Time
	fetchErr error
	listErr  error
	fetched  int
}

func (g *fakeGit) FetchIfOld(context.Context, string, time.Duration, time.Time) (time.Time, error) {
	g.fetched++
	return g.last, g.fetchErr
}

func (g *fakeGit) Files(context.Context, string, string) ([]string, error) {
	if g.listErr != nil {
		return nil, g.listErr
	}
	return slices.Sorted(maps.Keys(g.files)), nil
}

func (g *fakeGit) Show(_ context.Context, _, file string) ([]byte, error) {
	b, ok := g.files[file]
	if !ok {
		return nil, errors.New("no such file")
	}
	return []byte(b), nil
}

func (g *fakeGit) Blobs(context.Context, string, string) (map[string]string, error) {
	return nil, errors.New("not the fake's to say")
}

func (g *fakeGit) Blame(context.Context, string, string) ([]spec.Blamed, error) {
	return nil, errors.New("not the fake's to say")
}

func (g *fakeGit) Status(context.Context, string) (spec.Worktree, error) {
	return spec.Worktree{}, errors.New("not the fake's to say")
}

func (g *fakeGit) NoRemote(context.Context, string) ([]string, error) {
	return nil, errors.New("not the fake's to say")
}

func (g *fakeGit) Root(context.Context, string) (string, error) {
	return "", errors.New("not the fake's to say")
}

func (g *fakeGit) LastCommit(context.Context, string, []string) (spec.LastCommit, error) {
	return spec.LastCommit{}, errors.New("not the fake's to say")
}

// The run logs parse what a spec.Git hands them and run
// no git of their own. A fetch that fails lists the last fetched ref's
// Markdown, with a *Stale that says when that was; a clone with nothing
// to list is an error that names the failed fetch too.
//
// What it costs when this fails: a loaded machine whose fetch times out
// gives every brief no run log, or a stale one it does not call stale.
func TestARunLogReadsThroughItsGitAndSaysWhenItIsStale(t *testing.T) {
	ctx := context.Background()
	last := time.Date(2026, 10, 24, 21, 5, 0, 0, time.UTC)
	g := &fakeGit{files: map[string]string{
		"docs/runs/2026-10-24.md": "NOW (hub): hq#12\n",
		"docs/runs/notes.txt":     "NOW (hub): not a log\n",
	}, last: last, fetchErr: errors.New("timed out")}
	src := Git{Clone: "/clone", Repo: "acme/hq", Dir: "docs/runs", Remote: g}
	files, err := src.Files(ctx)
	st, ok := StaleOf(err)
	if !slices.Equal(files, []string{"docs/runs/2026-10-24.md"}) || !ok || !st.Last.Equal(last) ||
		st.Error() != "run log as of 2026-10-24 21:05Z; the fetch just failed: timed out" || g.fetched != 1 {
		t.Fatalf("a failed fetch: %v %v (fetched %d)", files, err, g.fetched)
	}
	if l, ok, err := Now(ctx, src, files, "hub"); err != nil || !ok || l.Text != "NOW (hub): hq#12" {
		t.Errorf("the stale ref's line: %+v %v %v", l, ok, err)
	}
	g.listErr = errors.New("no ref")
	if _, err := src.Files(ctx); err == nil || err.Error() != "no ref (and the fetch failed: timed out)" {
		t.Errorf("nothing to list: %v", err)
	}
	g.fetchErr, g.listErr = nil, nil
	if _, err := src.Files(ctx); err != nil {
		t.Errorf("a fetch that worked: %v", err)
	}
}

// A Git built without SourceWith has no Remote, and reading it
// is an error that says so, never a nil dereference.
//
// What it costs when this fails: a caller that builds a Git by hand panics
// the brief, the report or the push hook's proof, instead of reading no run log.
func TestAGitWithNoRemoteSaysSo(t *testing.T) {
	ctx := context.Background()
	g := Git{Clone: "/clone", Repo: "acme/hq", Dir: "docs/runs"}
	if _, err := g.Files(ctx); !errors.Is(err, ErrNoRemote) {
		t.Errorf("Files: %v, want ErrNoRemote", err)
	}
	if _, err := g.Read(ctx, "docs/runs/2026-10-24.md"); !errors.Is(err, ErrNoRemote) {
		t.Errorf("Read: %v, want ErrNoRemote", err)
	}
	if _, err := g.Blobs(ctx); !errors.Is(err, ErrNoRemote) {
		t.Errorf("Blobs: %v, want ErrNoRemote", err)
	}
	if _, err := g.Blame(ctx, "docs/runs/2026-10-24.md"); !errors.Is(err, ErrNoRemote) {
		t.Errorf("Blame: %v, want ErrNoRemote", err)
	}
}

// A roster with no [runs] is named by its own file, not skein.toml.
//
// What it costs when this fails: skein proven --file other.toml says
// skein.toml has no [runs], and a person adds [runs] to the wrong roster.
func TestNoRunsNamesTheRostersFile(t *testing.T) {
	f, err := formation.Parse("other.toml", acme(t))
	if err != nil {
		t.Fatal(err)
	}
	_, errs := ReadAll(context.Background(), f, time.Now(), nil)
	if len(errs) != 1 || !strings.HasPrefix(errs[0], "other.toml has no [runs]") {
		t.Errorf("a roster with no [runs] read from other.toml: %q", errs)
	}
}

// acme is the made-up roster acme.toml holds, which has no [runs].
func acme(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../formation/testdata/acme.toml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}
