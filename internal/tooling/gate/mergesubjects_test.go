package main

import (
	"strings"
	"testing"
)

// A push carries no merge whose subject names an agent's branch: git's default subject, merging
// main into one, or merging one, quoted, from origin or not. A neutral subject, and a branch
// whose name only holds skein somewhere else, pass. A refusal names the commit and the fix, and
// never the subject's words.
//
// What it costs when this fails: a merge made by git's default message publishes an agent's
// branch in a public repo's history, which keeps it for good.
func TestAMergeSubjectNamingAnAgentsBranchIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, in string
		code     int
		refused  []string
	}{
		{"main into an agent's branch", "a1b2c3d Merge branch 'main' into skein/builder-2-cache-fix\n", 1, []string{"a1b2c3d"}},
		{"an agent's branch merged", "b2c3d4e Merge branch 'skein/builder-2-cache-fix'\n", 1, []string{"b2c3d4e"}},
		{"an agent's branch from origin", "c3d4e5f Merge remote-tracking branch 'origin/skein/hub-notes' into drain-2026-01-01-1\n", 1, []string{"c3d4e5f"}},
		{"neutral", "d4e5f60 merge main\n", 0, nil},
		{"git's default for a neutral branch", "e5f6071 Merge branch 'drain-2026-01-01-1' into release-native-build\n", 0, nil},
		{"skein elsewhere in a branch name", "f607182 Merge branch 'reskein/notes' into my-skein/work\n", 0, nil},
		{"two, one named", "a1b2c3d merge main\nb2c3d4e Merge branch 'main' into skein/builder-2-x\n", 1, []string{"b2c3d4e"}},
		{"nothing pushed", "", 0, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var o, e strings.Builder
			if code := mergeSubjects(strings.NewReader(c.in), &lines{w: &o}, &lines{w: &e}); code != c.code {
				t.Errorf("exit %d, want %d: %s%s", code, c.code, o.String(), e.String())
			}
			out := o.String()
			if got := strings.Count(out, "merge-subjects: merge "); got != len(c.refused) {
				t.Errorf("%d refusals, want %d:\n%s", got, len(c.refused), out)
			}
			for _, commit := range c.refused {
				if !strings.Contains(out, "merge "+commit+" ") || !strings.Contains(out, `git merge --no-ff -m "merge main"`) {
					t.Errorf("the refusal does not name %s and the fix:\n%s", commit, out)
				}
			}
			if strings.Contains(out, "builder-2") || strings.Contains(out, "hub-notes") {
				t.Errorf("the refusal repeats the subject's words:\n%s", out)
			}
		})
	}
}
