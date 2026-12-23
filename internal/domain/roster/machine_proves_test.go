package roster

import (
	"strings"
	"testing"
)

// A [jobs.<name>.proves] table names each tier a run of the job proves, with
// the commands that count, read as written. A tier that is not one word, one
// that names no command and a command that is not a Bash(...) rule are each
// refused, naming the job and the tier.
//
// What it costs when this fails: a misspelt rule matches nothing, and every
// run of a proven tree runs again in full; or a tier skein proven --tier can't
// be asked about is taken.
func TestAJobsProvesReadsAndChecks(t *testing.T) {
	t.Parallel()
	body := "[jobs.tiers]\nslots = 1\ncommands = [\"Bash(npm run gates*)\"]\n" +
		"[jobs.tiers.proves]\nstop = [\"Bash(npm run gates -- --tier=stop*)\"]\nfast = [\"Bash(npm run gates:fast*)\"]\n"
	c, err := parseMachine("machine.toml", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Jobs["tiers"].Proves
	if len(p) != 2 || p["stop"][0] != "Bash(npm run gates -- --tier=stop*)" || p["fast"][0] != "Bash(npm run gates:fast*)" {
		t.Fatalf("proves was not read: %+v", p)
	}
	for body, want := range map[string]string{
		"[jobs.t]\nslots = 1\nproves = { stop = [] }\n":                  "jobs.t.proves.stop names no command",
		"[jobs.t]\nslots = 1\nproves = { \"a tier\" = [\"Bash(x)\"] }\n": `jobs.t.proves: "a tier" is not a tier's name`,
		"[jobs.t]\nslots = 1\nproves = { stop = [\"npm run x\"] }\n":     `jobs.t.proves.stop: "npm run x" is not a Bash(...) rule`,
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}
