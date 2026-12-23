package roster

import (
	"slices"
	"strings"
	"testing"
)

// [push] gate is full where unset, light where set so, with hosted read
// only under light; a value it does not know, a hosted list under full and
// an empty id are refused, naming the key, and a misspelt key is said with
// the one it meant.
//
// What it costs when this fails: a machine's owner sets the push light and
// the hook runs every compiler anyway, or a typo leaves a machine light that
// was meant full.
func TestPushGateIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]Push{
		"":                           {},
		"[push]\ngate = \"full\"\n":  {Gate: PushFull},
		"[push]\ngate = \"light\"\n": {Gate: PushLight},
		"[push]\ngate = \"light\"\nhosted = [\"new-tests\", \"os-files\"]\n": {Gate: PushLight, Hosted: []string{"new-tests", "os-files"}},
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if err != nil || c.Push.Gate != want.Gate || !slices.Equal(c.Push.Hosted, want.Hosted) || c.Push.Light() != (want.Gate == PushLight) {
			t.Errorf("%q: %+v, %v; want %+v", body, c.Push, err, want)
		}
	}
	for body, want := range map[string]string{
		"[push]\ngate = \"heavy\"\n":                     `push.gate: "heavy" is not one of full, light`,
		"[push]\nhosted = [\"lint\"]\n":                  `push.hosted names what a light push leaves to the hosted run, and push.gate is ""`,
		"[push]\ngate = \"full\"\nhosted = [\"lint\"]\n": `push.gate is "full"`,
		"[push]\ngate = \"light\"\nhosted = [\" \"]\n":   "push.hosted: a member's id is empty",
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
	c, err := parseMachine("machine.toml", []byte("[push]\ngates = \"light\"\n"))
	if err != nil || len(c.Unknown) != 1 || !strings.Contains(c.Unknown[0].Msg, "Did you mean gate?") || c.Push.Light() {
		t.Errorf("a misspelt gate: %+v, %v; want it said with gate, and the push full", c, err)
	}
	for _, v := range []string{"", "full", "light"} {
		if got, err := ParsePushGate(v); err != nil || got != v {
			t.Errorf("ParsePushGate(%q) = %q, %v", v, got, err)
		}
	}
	if _, err := ParsePushGate("Light"); err == nil {
		t.Error("ParsePushGate read Light, a value it does not know")
	}
}
