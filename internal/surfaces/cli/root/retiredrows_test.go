package root

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// typed is a row's old name as a person types it, each word in angle brackets
// a name.
func typed(old string) []string {
	words := strings.Fields(strings.NewReplacer("<name>", "hub", "<team>", "core").Replace(old))
	if old == retired.Apply {
		return []string{"agent", "stop", "hub", old}
	}
	if strings.HasPrefix(old, "--") {
		return append([]string{"agent"}, words[0], "acme")
	}
	if last := words[len(words)-1]; last == "--fleet" || last == "--name" {
		return append(words, "acme")
	}
	return words
}

// Every name the table retires is refused, exit 2, with the table's own line,
// and what replaces it is a command or a flag of this build.
//
// What it costs when this fails: an old name acts under its old meaning, or a
// person is sent from one name that is refused to another that is unknown.
func TestEveryRetiredNameIsRefusedForOneThatWorks(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	tree := newRoot("", "")
	n := 0
	for _, r := range retired.All() {
		if r.New != "" && (r.Kind == retired.Command || r.Kind == retired.Flag && !strings.HasPrefix(r.New, "--")) {
			if why := checkLine(tree, "skein "+r.New); why != "" {
				t.Errorf("%s is now %s, which is not one: %s", r.Old, r.New, why)
			}
		}
		if r.Kind != retired.Command && r.Kind != retired.Flag {
			continue
		}
		n++
		out, errOut, code := runStreams(t, typed(r.Old))
		if code != 2 || !strings.Contains(out, r.Line()) && !strings.Contains(out, ": now skein ") && !strings.Contains(out, ": now --") && !strings.Contains(out, ": gone in 0.6") || !strings.Contains(errOut, "reason: renamed") {
			t.Errorf("skein %s: exit %d\n%s%s", strings.Join(typed(r.Old), " "), code, out, errOut)
		}
	}
	if n < 40 {
		t.Fatalf("%d rows tried, so this proves little", n)
	}
}

// A person's SKEIN_PROJECT is refused with the table's line, and one in an
// agent's session is read: skein put it there.
//
// What it costs when this fails: a person's old setting picks a fleet in
// silence, or every agent of 0.5 is refused at its next command.
func TestAPersonsOldVariableIsRefused(t *testing.T) {
	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_FLEET", "")
	t.Setenv("SKEIN_AGENT", "")
	want, _ := retired.Find(retired.Env, "SKEIN_PROJECT")
	if out, _, code := runStreams(t, []string{"agent"}); code != 2 || !strings.Contains(out, want.Line()) {
		t.Errorf("a person's: exit %d\n%s", code, out)
	}
	if err := os.Setenv("SKEIN_AGENT", "hub"); err != nil { //nolint:usetesting // set again: t.Setenv above puts it back
		t.Fatal(err)
	}
	if out, _, _ := runStreams(t, []string{"agent"}); strings.Contains(out, want.Line()) {
		t.Errorf("an agent's is refused:\n%s", out)
	}
}
