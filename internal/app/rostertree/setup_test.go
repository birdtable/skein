package rostertree

import (
	"slices"
	"strings"
	"testing"
)

// [repos."owner/name".setup] is the repo's setup step: a command, the job
// it runs in, when it runs, the files whose change runs it again and the
// environment it is given. check refuses a step that runs nothing, in no
// job or at no time, a when it does not know, a change with no inputs, an
// input that leaves the repo and an env name a shell would not take, each
// naming the line.
//
// What it costs when this fails: a step that can never run is read as
// declared, or an input with .. hashes a file outside the repo.
func TestARepoDeclaresItsSetupStep(t *testing.T) {
	t.Parallel()
	const step = "\n[repos.\"acme/hq\".setup]\nrun = [\"make\", \"deps\"]\njob = \"build\"\nwhen = [\"create\", \"change\"]\ninputs = [\"deps.lock\"]\nenv = { DEPS_STORE = \"/srv/store\" }\n"
	f, err := ParseRoster("skein.toml", []byte(top+step+hubOnly))
	if err != nil {
		t.Fatal(err)
	}
	s := f.RepoSetup("acme/hq")
	if s == nil || !slices.Equal(s.Run, []string{"make", "deps"}) || s.Job != "build" || !slices.Equal(s.When, []string{"create", "change"}) ||
		!slices.Equal(s.Inputs, []string{"deps.lock"}) || s.Env["DEPS_STORE"] != "/srv/store" {
		t.Errorf("RepoSetup: %+v", s)
	}
	if f.RepoSetup("acme/other") != nil {
		t.Error("a repo with no setup step has one")
	}
	for bad, says := range map[string]string{
		"run = []\njob = \"j\"\nwhen = [\"create\"]":                                "run is empty",
		"run = [\"x\"]\nwhen = [\"create\"]":                                        "job is empty",
		"run = [\"x\"]\njob = \"j\"":                                                "when is empty",
		"run = [\"x\"]\njob = \"j\"\nwhen = [\"start\"]":                            `when "start" is not "create" or "change"`,
		"run = [\"x\"]\njob = \"j\"\nwhen = [\"change\"]":                           `when "change" names no inputs`,
		"run = [\"x\"]\njob = \"j\"\nwhen = [\"change\"]\ninputs = [\"../a\"]":      `"../a" is not a path inside the repo`,
		"run = [\"x\"]\njob = \"j\"\nwhen = [\"change\"]\ninputs = [\"/a\"]":        `"/a" is not a path inside the repo`,
		"run = [\"x\"]\njob = \"j\"\nwhen = [\"change\"]\ninputs = [\"./a\"]":       `"./a" is not a path inside the repo`,
		"run = [\"x\"]\njob = \"j\"\nwhen = [\"create\"]\nenv = { \"1X\" = \"y\" }": `env "1X" is not a variable's name`,
	} {
		_, err := ParseRoster("skein.toml", []byte(top+"\n[repos.\"acme/hq\".setup]\n"+bad+"\n"+hubOnly))
		if err == nil || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), "skein.toml:") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
