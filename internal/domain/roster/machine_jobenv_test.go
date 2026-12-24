package roster

import (
	"strings"
	"testing"
)

// A job's env table is read as written, a name of the run's temp folder too,
// which skein job ignores; and the cores and the slot skein job sets itself, a
// name no variable can have and a ${ with no } are refused, each named.
//
// What it costs when this fails: a go job's limits written in machine.toml
// never reach its runs and every slot takes the machine's cores, or a line
// skein job only ignores makes the whole file an error.
func TestAJobsEnvTableIsReadAndChecked(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[jobs.tests]\nslots = 2\ncores = 2\nenv = { GOMAXPROCS = \"${SKEIN_CORES}\", GOFLAGS = \"${GOFLAGS} -p=${SKEIN_CORES}\", TMPDIR = \"/var/x\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if env := c.Jobs["tests"].Env; env["GOMAXPROCS"] != "${SKEIN_CORES}" || env["GOFLAGS"] != "${GOFLAGS} -p=${SKEIN_CORES}" || len(env) != 3 {
		t.Errorf("the env table was not read as written: %v", env)
	}
	for body, want := range map[string]string{
		"SKEIN_CORES = \"4\"":  "jobs.t.env: SKEIN_CORES is set by skein job",
		"SKEIN_JOB = \"x\"":    "jobs.t.env: SKEIN_JOB is set by skein job",
		"\"A B\" = \"1\"":      "jobs.t.env: \"A B\" is not a name",
		"GOFLAGS = \"-p=${N\"": "jobs.t.env.GOFLAGS: \"-p=${N\" opens ${ with no }",
	} {
		_, err := parseMachine("machine.toml", []byte("[jobs.t]\nslots = 1\nenv = { "+body+" }\n"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("env { %s }: %v, want %q", body, err, want)
		}
	}
}
