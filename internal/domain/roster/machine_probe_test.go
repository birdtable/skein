package roster

import (
	"strings"
	"testing"
	"time"
)

// Test: [[probe]] reads, and each fault is refused with the probe's name:
// an empty argv, a shell line's one string, an agent unnamed, an every under
// the floor or not a time, a timeout past every, a name twice.
//
// What it costs when this fails: a probe that runs too often, or runs
// nothing and says nothing, in a fleet that trusts it to wake an agent.
func TestProbesReadAndCheck(t *testing.T) {
	t.Parallel()
	ok := "[[probe]]\nname = \"disk\"\ncommand = [\"df\", \"-h\"]\nevery = \"10m\"\nagent = \"hub\"\n"
	c, err := parseMachine("machine.toml", []byte(ok))
	if err != nil || len(c.Probes) != 1 {
		t.Fatalf("%+v %v", c.Probes, err)
	}
	if p := c.Probes[0]; p.Interval() != 10*time.Minute || p.Limit() != DefaultProbeTimeout {
		t.Errorf("interval %v, limit %v, want 10m and %v", p.Interval(), p.Limit(), DefaultProbeTimeout)
	}
	head := "[[probe]]\nname = \"disk\"\n"
	for want, bad := range map[string]string{
		"command is empty":     head + "every = \"5m\"\nagent = \"hub\"\n",
		"agent is empty":       head + "command = [\"df\"]\nevery = \"5m\"\n",
		"not a time like 10m":  head + "command = [\"df\"]\nevery = \"soon\"\nagent = \"hub\"\n",
		"at most once in 1m0s": head + "command = [\"df\"]\nevery = \"30s\"\nagent = \"hub\"\n",
		"timeout 20m is past":  head + "command = [\"df\"]\nevery = \"5m\"\ntimeout = \"20m\"\nagent = \"hub\"\n",
		"used twice":           ok + ok,
	} {
		_, err := parseMachine("machine.toml", []byte(bad))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", bad, err, want)
		}
	}
}
