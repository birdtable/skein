package github

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// a ref's check runs are read through gh api, each its name,
// how it ended, its commit and its details url. A run that has not ended says
// where it is (queued, in_progress), never a pass; an answer cut short or one
// gh cannot give is an error, never a shorter or an empty list (R5).
//
// What it costs when this fails: the CI source turns a queued run into a
// proof, or a forge that is down into a ref with no checks to wait for.
func TestChecks(t *testing.T) {
	ctx := context.Background()
	fakeGh(t, "checks.json")
	got, err := Reader{}.Checks(ctx, "acme/shop", "9f3c2a1")
	want := []spec.Check{
		{Name: "check", State: "success", Conclusion: "success", HeadSHA: "9f3c2a1", DetailsURL: "https://ci.example.com/runs/1"},
		{Name: "race", State: "failure", Conclusion: "failure", HeadSHA: "9f3c2a1", DetailsURL: "https://ci.example.com/runs/2"},
		{Name: "accept", State: "queued", HeadSHA: "9f3c2a1", DetailsURL: "https://ci.example.com/runs/3"},
		{Name: "lint", State: "in_progress", HeadSHA: "9f3c2a1", DetailsURL: "https://ci.example.com/runs/4"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, c := range got {
		if c.Conclusion == "" && (c.State == "success" || c.State == "") {
			t.Errorf("%s has no conclusion and reads as %q", c.Name, c.State)
		}
	}

	fakeGh(t, "")
	if got, err := (Reader{}).Checks(ctx, "acme/shop", "9f3c2a1"); err == nil || got != nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("gh failed: %+v %v", got, err)
	}
	for name, body := range map[string]string{
		"an answer with no total":    `{"check_runs":[]}`,
		"a list cut short":           `{"total_count":3,"check_runs":[{"name":"check","status":"completed","conclusion":"success"}]}`,
		"a run with no name":         `{"total_count":1,"check_runs":[{"status":"queued"}]}`,
		"a run with no state":        `{"total_count":1,"check_runs":[{"name":"check"}]}`,
		"an answer that is not JSON": `<html>`,
	} {
		fakeGhBody(t, body)
		if got, err := (Reader{}).Checks(ctx, "acme/shop", "main"); err == nil || got != nil {
			t.Errorf("%s read as %+v", name, got)
		}
	}
	fakeGhBody(t, `{"total_count":0,"check_runs":[]}`)
	if got, err := (Reader{}).Checks(ctx, "acme/shop", "main"); err != nil || len(got) != 0 {
		t.Errorf("a ref with no runs: %+v %v", got, err)
	}
	for _, c := range [][2]string{{"acme", "main"}, {"acme/shop", ""}, {"acme/shop", "a/../b"}, {"acme/shop", "-x"}, {"acme/shop", "a b"}} {
		if _, err := (Reader{}).Checks(ctx, c[0], c[1]); err == nil {
			t.Errorf("%q on %q was read", c[0], c[1])
		}
	}
}

// fakeGhBody points the fake gh at body.
func fakeGhBody(t *testing.T, body string) {
	t.Helper()
	fakeGh(t, "")
	state := filepath.Join(t.TempDir(), "answer.json")
	if err := os.WriteFile(state, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_FAKE_GH_STATE", state)
}

// DefaultBranch: a repo's default branch, read through gh api,
// and an answer with none is an error, never a guessed "main" (R5).
//
// What it costs when this fails: a repo whose answer lacks the branch is
// built from a "main" nobody named.
func TestDefaultBranch(t *testing.T) {
	ctx := context.Background()
	fakeGhBody(t, `{"default_branch":"trunk"}`)
	if got, err := (Reader{}).DefaultBranch(ctx, "acme/shop"); err != nil || got != "trunk" {
		t.Errorf("%q %v", got, err)
	}
	fakeGhBody(t, `{}`)
	if got, err := (Reader{}).DefaultBranch(ctx, "acme/shop"); err == nil || got != "" {
		t.Errorf("an answer with no default branch read as %q", got)
	}
	fakeGh(t, "")
	if got, err := (Reader{}).DefaultBranch(ctx, "acme/shop"); err == nil || got != "" {
		t.Errorf("gh failed: %q %v", got, err)
	}
	if _, err := (Reader{}).DefaultBranch(ctx, "acme"); err == nil {
		t.Error("a repo that is not owner/name was read")
	}
}
