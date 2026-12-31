package ciforge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

const (
	sha  = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	tree = "9f4d96d5b00d98959ea9960f069585ce42b1349a"
)

// fixtureChecks are testdata/checkruns.json's runs as the forge's reader
// hands them over: State the conclusion where there is one, else the status.
func fixtureChecks(t *testing.T) []spec.Check {
	t.Helper()
	b, err := os.ReadFile("testdata/checkruns.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Runs []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HeadSHA    string `json:"head_sha"`
			DetailsURL string `json:"details_url"`
		} `json:"check_runs"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	var out []spec.Check
	for _, r := range v.Runs {
		state := r.Conclusion
		if state == "" {
			state = r.Status
		}
		out = append(out, spec.Check{Name: r.Name, State: state, Conclusion: r.Conclusion, HeadSHA: r.HeadSHA, DetailsURL: r.DetailsURL})
	}
	return out
}

// runsOver is a Runs of acme/app at sha over checks, its trees read by a
// fake of gitread's CommitTree that knows sha's tree alone.
func runsOver(checks []spec.Check, checksErr error) *Runs {
	return &Runs{
		Repo: "acme/app", SHA: sha, Clone: "/box/acme",
		Checks: func(_ context.Context, repo, ref string) ([]spec.Check, error) {
			if repo != "acme/app" || ref != sha {
				return nil, errors.New("asked for another repo or ref")
			}
			return checks, checksErr
		},
		Tree: func(_ context.Context, dir, rev string) (string, error) {
			if filepath.ToSlash(dir) == "/box/acme" && rev == sha {
				return tree, nil
			}
			return "", errors.New("no such commit in the clone")
		},
	}
}

// The fixture's three check runs come back as three proofs on the commit's
// tree: lint's success a pass, test's failure a fail, and e2e's cancelled
// run unread, never a pass nor a fail. Each names its check as the claim,
// the forge's repo as the checker and the run's URL as the evidence, and
// the commit read once is the end of the source.
//
// What it costs when this fails: a cancelled run reads as a verdict, so a
// change nobody tested is proven, or failed for nothing, on its tree.
func TestRuns(t *testing.T) {
	t.Parallel()
	r := runsOver(fixtureChecks(t), nil)
	proofs, next, err := r.Runs("")
	if err != nil {
		t.Fatal(err)
	}
	want := []spec.Proof{
		{Tree: tree, Claim: "lint", Verdict: Pass, Checker: "forge:acme/app", Evidence: "https://example.com/acme/app/actions/runs/101"},
		{Tree: tree, Claim: "test", Verdict: Fail, Checker: "forge:acme/app", Evidence: "https://example.com/acme/app/actions/runs/102"},
		{Tree: tree, Claim: "e2e", Verdict: Unread, Checker: "forge:acme/app", Evidence: "https://example.com/acme/app/actions/runs/103"},
	}
	if !slices.Equal(proofs, want) {
		t.Errorf("the fixture's runs read as\n%+v\nwant\n%+v", proofs, want)
	}
	if more, end, err := r.Runs(next); err != nil || len(more) != 0 || end != next {
		t.Errorf("Runs(%q) after the commit: %d proofs, cursor %q, %v; want none, the same cursor", next, len(more), end, err)
	}
}

// A conclusion is a pass only as success and a fail only as a failure the
// run reported; every other word, and none, is unread.
func TestRunsVerdictOfEachConclusion(t *testing.T) {
	t.Parallel()
	for conclusion, want := range map[string]string{
		"success": Pass, "failure": Fail, "timed_out": Fail, "startup_failure": Fail,
		"cancelled": Unread, "skipped": Unread, "neutral": Unread, "action_required": Unread,
		"stale": Unread, "": Unread, "something new": Unread,
	} {
		if got := Verdict(conclusion); got != want {
			t.Errorf("conclusion %q is %q, want %q", conclusion, got, want)
		}
	}
}

// What can't be read says so: runs the forge could not list are ErrUnread,
// never an empty page; a run whose commit's tree is not in the clone, or
// with no tree reader, is unread on no tree whatever it concluded; a run
// with no URL points at the forge's own record; and a cursor that is not
// the commit is refused.
func TestRunsUnread(t *testing.T) {
	t.Parallel()
	if _, _, err := runsOver(nil, errors.New("gh: 502")).Runs(""); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("a forge that could not list: %v, want ErrUnread", err)
	}
	other := []spec.Check{{Name: "lint", State: "success", Conclusion: "success", HeadSHA: "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391"}}
	proofs, _, err := runsOver(other, nil).Runs("")
	if err != nil || len(proofs) != 1 || proofs[0].Tree != "" || proofs[0].Verdict != Unread {
		t.Errorf("a run on a commit the clone does not hold: %+v, %v; want unread on no tree", proofs, err)
	}
	if proofs[0].Evidence != "acme/app@e69de29bb2d1d6434b8b29ae775ad8c2e48c5391 check lint" {
		t.Errorf("a run with no URL points at %q", proofs[0].Evidence)
	}
	r := runsOver(fixtureChecks(t), nil)
	r.Tree = nil
	if proofs, _, _ := r.Runs(""); len(proofs) != 3 || slices.ContainsFunc(proofs, func(p spec.Proof) bool { return p.Verdict != Unread }) {
		t.Errorf("no tree reader: %+v, want every proof unread", proofs)
	}
	if _, _, err := runsOver(nil, nil).Runs("elsewhere"); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("a cursor that is not the commit: %v, want ErrUnread", err)
	}
	if _, _, err := (&Runs{Repo: "acme/app", SHA: sha}).Runs(""); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("no reader of the checks: %v, want ErrUnread", err)
	}
}

// The source is held to the CI contract: verdicts are the three
// words, a run on no tree and a run that never concluded are unread, and
// each proof names its claim, its checker and its evidence.
func TestRunsHoldsTheCIContract(t *testing.T) {
	t.Parallel()
	contract.CI(t, func(*testing.T) contract.CICase {
		checks := []spec.Check{
			{Name: "lint", State: "success", Conclusion: "success", HeadSHA: sha, DetailsURL: "https://example.com/1"},
			{Name: "test", State: "failure", Conclusion: "failure", HeadSHA: sha, DetailsURL: "https://example.com/2"},
			{Name: "build", State: "in_progress", HeadSHA: sha},
			{Name: "docs", State: "success", Conclusion: "success", HeadSHA: "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391"},
		}
		return contract.CICase{CI: runsOver(checks, nil), Unconcluded: []string{"build"}, Treeless: []string{"docs"}}
	})
}
