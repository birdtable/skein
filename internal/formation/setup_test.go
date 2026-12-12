package formation

import (
	"slices"
	"strings"
	"testing"
)

// [repos."owner/name".setup] is the repo's setup step: a command, the
// files whose hash says which install it makes, the folders it keeps, the
// slot it runs in and the commands the hook holds to the hash. check
// refuses a step that runs, hashes or keeps nothing, a path that leaves
// the repo, an exclude inside no output, and a refuse rule that matches
// nothing, each naming the line.
//
// What it costs when this fails: a step with no inputs keys every install
// on one hash and clones a stale install into each worktree, or a path
// with .. clones a folder from outside the repo.
func TestARepoDeclaresItsSetupStep(t *testing.T) {
	t.Parallel()
	const step = "\n[repos.\"acme/hq\".setup]\nrun = [\"make\", \"deps\"]\ninputs = [\"deps.lock\"]\noutputs = [\"vendor\"]\njob = \"build\"\nrefuse = [\"Bash(make deps*)\"]\nwhy = \"vendor is made by skein warm\"\nexclude = [\"vendor/.cache\"]\n"
	f, err := Parse("skein.toml", []byte(top+step+roster))
	if err != nil {
		t.Fatal(err)
	}
	s := f.RepoSetup("acme/hq")
	if s == nil || !slices.Equal(s.Run, []string{"make", "deps"}) || !slices.Equal(s.Inputs, []string{"deps.lock"}) ||
		!slices.Equal(s.Outputs, []string{"vendor"}) || s.Job != "build" || s.Refuse[0] != "Bash(make deps*)" || s.Why == "" ||
		!slices.Equal(s.Exclude, []string{"vendor/.cache"}) {
		t.Errorf("RepoSetup: %+v", s)
	}
	if f.RepoSetup("acme/other") != nil {
		t.Error("a repo with no setup step has one")
	}
	for bad, says := range map[string]string{
		"run = []\ninputs = [\"a\"]\noutputs = [\"b\"]\njob = \"j\"":                   "run is empty",
		"run = [\"x\"]\noutputs = [\"b\"]\njob = \"j\"":                                "inputs is empty",
		"run = [\"x\"]\ninputs = [\"a\"]\njob = \"j\"":                                 "outputs is empty",
		"run = [\"x\"]\ninputs = [\"../a\"]\noutputs = [\"b\"]":                        `"../a" is not a path inside the repo`,
		"run = [\"x\"]\ninputs = [\"a\"]\noutputs = [\"/b\"]":                          `"/b" is not a path inside the repo`,
		"run = [\"x\"]\ninputs = [\"./a\"]\noutputs = [\"b\"]":                         `"./a" is not a path inside the repo`,
		"run = [\"x\"]\ninputs = [\"a\"]\noutputs = [\"b\"]\nrefuse = [\"make deps\"]": `refuse "make deps" is not a Bash(...) rule`,
		"run = [\"x\"]\ninputs = [\"a\"]\noutputs = [\"b\"]\nrefuse = [\"Bash( )\"]":   `refuse "Bash( )" is not a Bash(...) rule`,
		"run = [\"x\"]\ninputs = [\"a\"]\noutputs = [\"b\"]":                           "job is empty",
		"run = [\"x\"]\ninputs = [\"a\"]\noutputs = [\"b\"]\nexclude = [\"../c\"]":     `"../c" is not a path inside the repo`,
		"run = [\"x\"]\ninputs = [\"a\"]\noutputs = [\"b\"]\nexclude = [\"c/.cache\"]": `exclude "c/.cache" is inside no output`,
	} {
		_, err := Parse("skein.toml", []byte(top+"\n[repos.\"acme/hq\".setup]\n"+bad+"\n"+roster))
		if err == nil || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), "skein.toml:") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
