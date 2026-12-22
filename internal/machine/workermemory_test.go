package machine

import (
	"strings"
	"testing"
)

// [engine] worker_memory is a worker's soft limit: unset it follows the
// live heap, a size of 64M or more holds it there, off sets none; worker_gc
// is the collector's percent, Go's own unset. Anything else is refused,
// naming the key.
//
// What it costs when this fails: a machine whose fleets are large cannot
// lift the limit its workers' collectors thrash against, or a typo sets a
// limit of a few bytes and every worker spends its cores collecting.
func TestAWorkersMemoryAndCollectorAreReadOrRefused(t *testing.T) {
	t.Parallel()
	type hold struct {
		limit int64
		off   bool
		gc    int
	}
	for body, want := range map[string]hold{
		"":                                    {},
		"[engine]\nworker_memory = \"1G\"\n":  {limit: 1 << 30},
		"[engine]\nworker_memory = \"64M\"\n": {limit: 64 << 20},
		"[engine]\nworker_memory = \"off\"\n": {off: true},
		"[engine]\nworker_gc = 200\n":         {gc: 200},
		"[engine]\nworker_memory = \"512MiB\"\nworker_gc = 50\n": {limit: 512 << 20, gc: 50},
	} {
		c, err := ParseConfig("machine.toml", []byte(body))
		var got hold
		if err == nil {
			got.limit, got.off = c.Engine.WorkerMemoryLimit()
			got.gc = c.Engine.WorkerGCPercent()
		}
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v; want %+v", body, got, err, want)
		}
	}
	for body, want := range map[string]string{
		"[engine]\nworker_memory = \"32M\"\n":  `engine.worker_memory "32M" is not a size of 64M or more`,
		"[engine]\nworker_memory = \"lots\"\n": `engine.worker_memory "lots" is not a size`,
		"[engine]\nworker_memory = \"none\"\n": `engine.worker_memory "none" is not a size`,
		"[engine]\nworker_gc = 10\n":           `engine.worker_gc is 10`,
	} {
		if _, err := ParseConfig("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// [engine] worker_profile names the folder a worker writes its allocation
// profile into; the variable in the Engine's environment, where set, wins.
//
// What it costs when this fails: the profile a person asked for is written
// nowhere, or an environment variable set to take a profile once is
// ignored beside a file's setting.
func TestAWorkersProfileFolderIsTheEnvironmentsThenTheFiles(t *testing.T) {
	t.Parallel()
	c, err := ParseConfig("machine.toml", []byte("[engine]\nworker_profile = \"/var/prof\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Engine.WorkerProfileDir(""); got != "/var/prof" {
		t.Errorf("with no variable the folder is %q, want the file's", got)
	}
	if got := c.Engine.WorkerProfileDir("/tmp/once"); got != "/tmp/once" {
		t.Errorf("with the variable set the folder is %q, want the variable's", got)
	}
	if got := (Engine{}).WorkerProfileDir(""); got != "" {
		t.Errorf("with neither set the folder is %q, want none", got)
	}
}
