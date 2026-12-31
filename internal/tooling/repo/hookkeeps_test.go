package repo

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// keeps is the variables a hook's line has hatch hand on to the gate, by its
// --keep.
func keeps(hook string) []string {
	var out []string
	words := strings.Fields(hook)
	for i, w := range words {
		list, given := strings.CutPrefix(w, "--keep=")
		if w == "--keep" && i+1 < len(words) {
			list, given = words[i+1], true
		}
		if given {
			out = append(out, strings.Split(list, ",")...)
		}
	}
	return out
}

// retiredKeeps is what each retired variable a hook's line keeps is now.
func retiredKeeps(hook string) []string {
	var out []string
	for _, v := range keeps(hook) {
		if n, ok := retired.Find(retired.Env, v); ok {
			out = append(out, n.Line())
		}
	}
	return out
}

// No hook keeps a variable kernel/retired holds, and the push hook keeps the
// three that say who waits for a slot (jobs.Identity).
//
// What it costs when this fails: skein refuses the old name where the new one
// was dropped, so the gate reads no proof and takes no slot, or a push waits
// in the queue as nobody's.
func TestNoHookKeepsARetiredVariable(t *testing.T) {
	t.Parallel()
	hooks := filesIn(t, func(rel string) bool { return path.Dir(rel) == "hooks" })
	if !slices.Contains(hooks, "hooks/pre-push") {
		t.Fatalf("hooks/pre-push is not among the hooks: %q", hooks)
	}
	for _, h := range hooks {
		b, err := os.ReadFile(filepath.Join(root(t), filepath.FromSlash(h)))
		if err != nil {
			t.Fatal(err)
		}
		for _, says := range retiredKeeps(string(b)) {
			t.Errorf("%s keeps %s", h, says)
		}
		if h != "hooks/pre-push" {
			continue
		}
		for _, who := range []string{"SKEIN_FLEET", "SKEIN_AGENT", "SKEIN_KIND"} {
			if !slices.Contains(keeps(string(b)), who) {
				t.Errorf("%s drops %s, which says who waits for the push slot", h, who)
			}
		}
	}
	i := slices.IndexFunc(retired.All(), func(n retired.Name) bool { return n.Kind == retired.Env })
	if i < 0 {
		t.Fatal("kernel/retired holds no variable")
	}
	old := retired.All()[i].Old
	for _, line := range []string{"hatch hook pre-push --keep SKEIN_AGENT," + old + " -- x", "hatch hook pre-push --keep=" + old} {
		if got := retiredKeeps(line); len(got) != 1 {
			t.Errorf("the control: %q names %q, want the one retired variable", line, got)
		}
	}
}
