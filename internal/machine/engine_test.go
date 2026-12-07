package machine

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: a machine's owner turns the restart off or
// sets its pause, and the Engine's unit says otherwise.
func TestEngineRestartIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]spec.ServiceRestart{
		"":                                     {},
		"[engine]\nrestart = \"on-failure\"\n": {},
		"[engine]\nrestart = \"off\"\n":        {Off: true},
		"[engine]\nrestart_pause = \"5s\"\n":   {Pause: 5 * time.Second},
		"[engine]\nrestart = \"off\"\nrestart_pause = \"5m\"\n": {Off: true, Pause: 5 * time.Minute},
	} {
		c, err := ParseConfig("machine.toml", []byte(body))
		if err != nil || c.Engine.ServiceRestart() != want {
			t.Errorf("%q: %+v, %v; want %+v", body, c.Engine.ServiceRestart(), err, want)
		}
	}
	for body, want := range map[string]string{
		"[engine]\nrestart = \"always\"\n":        `engine.restart "always" is not one of on-failure, off`,
		"[engine]\nrestart_pause = \"4s\"\n":      `engine.restart_pause "4s" is not a time`,
		"[engine]\nrestart_pause = \"5500ms\"\n":  `engine.restart_pause "5500ms" is not a time`,
		"[engine]\nrestart_pause = \"a while\"\n": `engine.restart_pause "a while" is not a time`,
	} {
		if _, err := ParseConfig("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}
