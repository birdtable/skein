package guard

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// tip3 is a branch whose tip tree t3 has no verdict and whose parent t2
// and grandparent t1 both have one: the nearest is c2.
var tip3 = []spec.Commit{{SHA: "c3c3c3c3c3c3c3", Tree: "3333333333"}, {SHA: "c2c2c2c2c2c2c2", Tree: "2222222222"}, {SHA: "c1c1c1c1c1c1c1", Tree: "1111111111"}}

// landing is a push of HEAD to main, the default branch, with commits cs.
func landing(strict bool, cs []spec.Commit, proven ...string) LandInput {
	in := LandInput{Strict: strict, Default: "main", Pushes: []LandPush{{Push: gate.Push{Src: "HEAD", Dst: "main"}, Commits: cs}}, Proven: map[string]bool{}}
	for _, t := range proven {
		in.Proven[t] = true
	}
	return in
}

// A landing on the default branch whose tree no green proof names
// is held when the roster asks (land_requires = "verdict") and recorded
// when it does not, naming the nearest proven commit, or saying none of
// the last LandWalk is; a proven tree, or a push to another branch, is no
// business of the rule. Whatever could not be read holds the same way, and
// says what. Pushes are decided in their order.
//
// What it costs when this fails: a gate lands a summary commit past the sha
// it ran on, and main holds a tree nobody saw; or a person is told to land
// a commit further back than the one that was proven.
func TestLand(t *testing.T) {
	gone := errors.New("unknown revision")
	for _, c := range []struct {
		name       string
		in         LandInput
		deny, held bool
		says       []string
	}{
		{"the nearest proven commit is named", landing(true, tip3, "2222222222", "1111111111"), true, true,
			[]string{"lands tree 3333333333 (commit c3c3c3c3c3c3) on main", "no E2E proof", "It is held: don't retry it", "nearest commit with a verdict is c2c2c2c2c2c2", "git push origin c2c2c2c2c2c2:main"}},
		{"recorded when the roster does not ask", landing(false, tip3, "1111111111"), false, true,
			[]string{"It goes through, and the landing is recorded", "c1c1c1c1c1c1:main"}},
		{"none of the walk is proven", landing(true, tip3), true, true, []string{"No earlier commit of HEAD in the last 50 has one"}},
		{"a proven tip lands", landing(true, tip3, "3333333333"), false, false, nil},
		{"a push to another branch", func() LandInput { in := landing(true, tip3); in.Pushes[0].Dst = "feature"; return in }(), false, false, nil},
		{"a push it cannot parse", LandInput{Strict: true, Unparsed: true}, true, true, []string{"could not tell", "is held", "Push the branch by name"}},
		{"a default branch it cannot read", LandInput{Strict: true, DefaultErr: gone}, true, true, []string{"is held: unknown revision"}},
		{"a branch it cannot name", LandInput{Strict: true, Default: "main", Pushes: []LandPush{{Push: gate.Push{Src: "HEAD"}}}}, true, true, []string{"the branch this push updates could not be read"}},
		{"commits it cannot read", func() LandInput { in := landing(true, nil); in.Pushes[0].Err = gone; return in }(), true, true, []string{"unknown revision"}},
		{"no commit at all", landing(true, nil), true, true, []string{"no commit of HEAD could be read"}},
		{"run logs it cannot read", func() LandInput { in := landing(true, tip3); in.ProofsErr = []string{"git fetch failed"}; return in }(), true, true, []string{"the run logs could not be read: git fetch failed"}},
		{"unread and the roster not asking", LandInput{Unparsed: true}, false, true, []string{"goes through, recorded"}},
		{"a docs-only push with no verdict lands", withCarries(landing(true, tip3), nil, "docs/runs/a.md", "README.md"), false, false, nil},
		{"a docs and a code path is held", withCarries(landing(true, tip3), nil, "docs/runs/a.md", "main.go"), true, true, []string{"lands tree 3333333333", "no E2E proof"}},
		{"paths it cannot read are held", withCarries(landing(true, tip3), errors.New("git diff failed")), true, true, []string{"could not read what this push carries: git diff failed"}},
		{"no paths to judge are held", withCarries(landing(true, tip3), nil), true, true, []string{"no E2E proof"}},
		{"one docs push and one code push: the code push is held", func() LandInput {
			in := withCarries(landing(true, tip3), nil, "docs/a.md")
			in.Pushes = append(in.Pushes, LandPush{Push: gate.Push{Src: "topic", Dst: "main"}, Commits: tip3, Carries: []string{"main.go"}})
			return in
		}(), true, true, []string{"No earlier commit of topic"}},
		{"the second push decides", func() LandInput {
			in := landing(true, []spec.Commit{{SHA: "c2c2c2c2c2c2c2", Tree: "2222222222"}}, "2222222222")
			in.Pushes = append(in.Pushes, LandPush{Push: gate.Push{Src: "topic", Dst: "main"}, Commits: tip3[:1]})
			return in
		}(), true, true, []string{"No earlier commit of topic"}},
	} {
		got := Land(c.in)
		if got.Deny != c.deny || got.Held != c.held {
			t.Errorf("%s: deny %v held %v, want %v %v: %s", c.name, got.Deny, got.Held, c.deny, c.held, got.Reason)
		}
		for _, w := range c.says {
			if !strings.Contains(got.Reason, w) {
				t.Errorf("%s: the words lack %q: %s", c.name, w, got.Reason)
			}
		}
		if c.says == nil && got.Reason != "" {
			t.Errorf("%s: %s", c.name, got.Reason)
		}
	}
}

// withCarries sets the gate's allow_paths (docs and Markdown) and what the
// first push carries.
func withCarries(in LandInput, err error, paths ...string) LandInput {
	in.AllowPaths = []string{"docs/**", "**/*.md"}
	in.Pushes[0].Carries, in.Pushes[0].CarriesErr = paths, err
	return in
}
