package retired

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// madeUp is testdata/rules.txt, a list of denies of every shape a roster
// writes them in: skein's old and new commands, other programs', and rules
// open on a *.
func madeUp(t *testing.T) []string {
	t.Helper()
	return linesOf(t, "rules.txt")
}

func linesOf(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// answersTo is what the four say of rules, a line each: how many rules, and
// a digest of them, since one open on a * says hundreds. Missing is asked of
// five at a time, as one rule that holds every line leaves nothing missing.
func answersTo(rules []string) []string {
	said := func(l []string) string {
		return fmt.Sprintf("%d %x", len(l), sha256.Sum256([]byte(strings.Join(l, "\n"))))[:16]
	}
	var out []string
	var missing [][]string
	for list := range slices.Chunk(rules, 5) {
		missing = append(missing, Missing(list)...)
	}
	for i, r := range rules {
		now := Denied(r)
		pattern := strings.TrimSuffix(strings.TrimPrefix(r, "Bash("), ")")
		out = append(out, fmt.Sprintf("%s\tdenied %s\twords %s\tmissing %s\treplaces %v", r, said(now), said(DeniedWords(pattern)), said(missing[i]), Replaces(r, now)))
	}
	return out
}

// What each rule holds is what v0.6.1 held, which worked every rule out anew
// each time: testdata/v0.6.1.txt is its code's own answers to the same rules,
// but for the denies open on a * that never say skein, which gain a new name
// only where their own text says the old one (about_test.go).
// They stand asked first, and asked again.
//
// What it costs when this fails: a deny stops holding a command it held, or
// holds one nobody denied, in every fleet at once.
func TestTheKeptAnswersAreTheOnesV061Gave(t *testing.T) {
	t.Parallel()
	rules, want := madeUp(t), linesOf(t, "v0.6.1.txt")
	for _, asked := range []string{"first", "again"} {
		got := answersTo(rules)
		if len(got) != len(want) {
			t.Fatalf("%s: %d answers, want %d", asked, len(got), len(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s:\n got %s\nwant %s", asked, got[i], want[i])
			}
		}
	}
}

// A caller that changes what it was handed changes no other's answer.
//
// What it costs when this fails: one agent's list loses a deny since another
// agent's was sorted or cut.
func TestACallersChangeReachesNoOther(t *testing.T) {
	t.Parallel()
	rules := []string{"Bash(skein stop *)", "Bash(skein park *)"}
	denied, held, missing := Denied(rules[0]), DeniedWords("skein stop *"), Missing(rules)
	for _, l := range [][]string{denied, held, missing[0]} {
		for i := range l {
			l[i] = "spoiled"
		}
	}
	missing[1] = nil
	again := slices.Concat(Denied(rules[0]), DeniedWords("skein stop *"), slices.Concat(Missing(rules)...))
	if slices.Contains(again, "spoiled") || len(Missing(rules)[1]) == 0 {
		t.Errorf("a caller's change is in the next answer: %q", again)
	}
}

// A kept answer is worked out once however many ask for it at once, and no
// more than twice what it may hold is ever kept, while one that is asked for
// again stays.
//
// What it costs when this fails: an Engine that guards many agents works one
// list out many times side by side, or grows for as long as it runs.
func TestAnAnswerIsWorkedOutOnceAndTheKeptAreBounded(t *testing.T) {
	t.Parallel()
	k := newKept[int](4)
	var mu sync.Mutex
	worked := map[string]int{}
	ask := func(key string) int {
		return k.of(key, func() int {
			mu.Lock()
			defer mu.Unlock()
			worked[key]++
			return len(key)
		})
	}
	var all sync.WaitGroup
	for range 50 {
		all.Go(func() {
			if got := ask("stays"); got != 5 {
				t.Errorf("the answer is %d, want 5", got)
			}
		})
	}
	all.Wait()
	for i := range 100 {
		ask(fmt.Sprint("other ", i))
		ask("stays")
		if n := len(k.now) + len(k.old); n > 8 {
			t.Fatalf("%d answers are kept, want 8 at most", n)
		}
	}
	if worked["stays"] != 1 {
		t.Errorf("an answer asked for throughout was worked out %d times, want once", worked["stays"])
	}
}
