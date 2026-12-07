package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A tier whose members took longer than its row says so in the summary, naming the longest,
// and one inside it says nothing. Neither changes the summary's exit.
//
// What it costs when this fails: a push grows past its budget with every member green or
// forgiven for load, and nobody is told.
func TestATierOverItsBudgetSaysSo(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	members := filepath.Join(dir, "members.yaml")
	budgets := filepath.Join(dir, "budgets.yaml")
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	row := func(id string) string {
		return "  - {id: " + id + ", tier: pre-push, kind: lint, run: " + id + ", cost: 1, os: [darwin], net: false}\n"
	}
	write("members.yaml", "format: 1\nmembers:\n"+row("quick")+row("slow"))
	write("budgets.yaml", "format: 1\nbudgets:\n  - {id: tier-pre-push, limit: 10, reason: \"a push\"}\n")
	now := time.Now()
	for id, took := range map[string]time.Duration{"quick": time.Second, "slow": 42 * time.Second} {
		write(id+".start", strconv.FormatInt(now.Add(-time.Minute).Unix(), 10)+"\n")
		write(id+".rc", "0\n")
		end := now.Add(-time.Minute).Add(took)
		if err := os.Chtimes(filepath.Join(dir, id+".rc"), end, end); err != nil {
			t.Fatal(err)
		}
	}
	said := func(args ...string) (string, int) {
		var out, errs strings.Builder
		code := run(append([]string{"-out", dir, "-members", members, "summary", "pre-push"}, args...), &out, &errs)
		return out.String() + errs.String(), code
	}
	want := "*** OVER BUDGET: pre-push took 42 s, its budget is 10 s (tier-pre-push in gate/budgets.yaml); the longest was slow, 42 s ***"
	if out, code := said(budgets); code != 0 || !strings.Contains(out, want) {
		t.Errorf("summary exited %d and said:\n%swant the line %q", code, out, want)
	}
	if out, _ := said(); strings.Contains(out, "OVER BUDGET") {
		t.Errorf("with no budgets file, summary said:\n%s", out)
	}
	write("budgets.yaml", "format: 1\nbudgets:\n  - {id: tier-pre-push, limit: 60, reason: \"a push\"}\n")
	if out, _ := said(budgets); strings.Contains(out, "OVER BUDGET") {
		t.Errorf("inside the budget, summary said:\n%s", out)
	}
}
