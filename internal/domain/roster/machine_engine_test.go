package roster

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
		c, err := parseMachine("machine.toml", []byte(body))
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
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// [engine] log_keep is how many day files of its log the Engine
// keeps, a week where unset, and skein fleet check refuses fewer than one.
//
// What it costs when this fails: the Engine keeps a count its owner did not
// set, or none at all.
func TestEngineLogKeepIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]int{
		"":                              DefaultEngineLogKeep,
		"[engine]\nlog_keep = 30\n":     30,
		"[engine]\nrestart = \"off\"\n": DefaultEngineLogKeep,
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if err != nil || c.Engine.LogKeepOr() != want {
			t.Errorf("%q: %d, %v; want %d", body, c.Engine.LogKeepOr(), err, want)
		}
	}
	if DefaultEngineLogKeep != 7 {
		t.Errorf("the default keeps %d days, and the docs say 7", DefaultEngineLogKeep)
	}
	for _, body := range []string{"[engine]\nlog_keep = 0\n", "[engine]\nlog_keep = -2\n"} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), "engine.log_keep") {
			t.Errorf("%q: %v, want engine.log_keep refused", body, err)
		}
	}
}

// What it costs when this fails: a machine keeps skein job's runs for a time
// its owner did not set, or keeps none and loses the history a landing's
// wait is read from.
func TestJobHistoryDaysAreReadOrRefused(t *testing.T) {
	t.Parallel()
	day := 24 * time.Hour
	for body, want := range map[string]time.Duration{
		"":                                 DefaultJobHistoryDays * day,
		"[engine]\njob_history_days = 7\n": 7 * day,
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if err != nil || c.Engine.JobHistoryKeep() != want {
			t.Errorf("%q: %s, %v; want %s", body, c.Engine.JobHistoryKeep(), err, want)
		}
	}
	if _, err := parseMachine("machine.toml", []byte("[engine]\njob_history_days = 0\n")); err == nil ||
		!strings.Contains(err.Error(), "engine.job_history_days is 0, and a job run is kept at least 1 day") {
		t.Errorf("job_history_days = 0: %v", err)
	}
}

// What it costs when this fails: a hung round or door is never ended, or
// one the owner bounded is ended at the default's time.
func TestEngineWatchdogBoundsAreReadOrRefused(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", nil)
	if limit, every := c.Engine.Door(); err != nil || c.Engine.Rounds() != DefaultRoundLimit || limit != DefaultDoorLimit || every != DefaultDoorEvery {
		t.Errorf("unset: %s, %s, %s, %v; want the defaults", c.Engine.Rounds(), limit, every, err)
	}
	c, err = parseMachine("machine.toml", []byte("[engine]\nround_limit = \"5m\"\ndoor_limit = \"10s\"\ndoor_every = \"20s\"\n"))
	if limit, every := c.Engine.Door(); err != nil || c.Engine.Rounds() != 5*time.Minute || limit != 10*time.Second || every != 20*time.Second {
		t.Errorf("set: %s, %s, %s, %v", c.Engine.Rounds(), limit, every, err)
	}
	for body, want := range map[string]string{
		"[engine]\nround_limit = \"59s\"\n":    `engine.round_limit "59s" is not a time in whole seconds of 1m0s or more`,
		"[engine]\ndoor_limit = \"4s\"\n":      `engine.door_limit "4s" is not a time in whole seconds of 5s or more`,
		"[engine]\ndoor_every = \"10500ms\"\n": `engine.door_every "10500ms" is not a time`,
		"[engine]\nround_limit = \"soon\"\n":   `engine.round_limit "soon" is not a time`,
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// What it costs when this fails: a fleet's worker that can never run is
// started again every ten seconds all night, or a machine's owner sets the
// bound and the Engine keeps another.
func TestTheWorkerBoundIsReadOrRefused(t *testing.T) {
	t.Parallel()
	type bound struct {
		most        int
		window, gap time.Duration
	}
	for body, want := range map[string]bound{
		"": {5, 30 * time.Minute, 10 * time.Second},
		"[engine]\nworker_restart_max = 3\nworker_restart_window = \"1h\"\nworker_restart_gap = \"30s\"\n": {3, time.Hour, 30 * time.Second},
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		var got bound
		if err == nil {
			got.most, got.window, got.gap = c.Engine.WorkerBound()
		}
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v; want %+v", body, got, err, want)
		}
	}
	for body, want := range map[string]string{
		"[engine]\nworker_restart_max = -1\n":          `engine.worker_restart_max -1 is not a count`,
		"[engine]\nworker_restart_window = \"soon\"\n": `engine.worker_restart_window "soon" is not a time`,
		"[engine]\nworker_restart_gap = \"0s\"\n":      `engine.worker_restart_gap "0s" is not a time`,
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// [engine] safety_round is the time between a fleet's safety rounds: unset,
// a minute and the roster's [sweep] every decides; a time of 10s or more;
// off for none; anything else refused, naming the key.
//
// What it costs when this fails: a machine's owner turns the safety round
// off or slows it, and every fleet still runs a round a minute; or a typo
// turns it off.
func TestTheSafetyRoundIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]struct {
		every time.Duration
		set   bool
	}{
		"":                                   {DefaultSafetyRound, false},
		"[engine]\nsafety_round = \"10m\"\n": {10 * time.Minute, true},
		"[engine]\nsafety_round = \"off\"\n": {0, true},
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if every, set := c.Engine.SafetyRounds(); err != nil || every != want.every || set != want.set {
			t.Errorf("%q: %s %v %v, want %s %v", body, every, set, err, want.every, want.set)
		}
	}
	for _, v := range []string{"5s", "never", "Off", "10500ms"} {
		body := "[engine]\nsafety_round = \"" + v + "\"\n"
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), `engine.safety_round "`+v+`"`) {
			t.Errorf("%q: %v, want it refused", body, err)
		}
	}
}

// What it costs when this fails: the Engine stops sooner than its owner set,
// between two commands typed in a row, or never.
func TestRestAfterIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]time.Duration{
		"":                                5 * time.Minute,
		"[engine]\nrest_after = \"1h\"\n": time.Hour,
	} {
		if c, err := parseMachine("machine.toml", []byte(body)); err != nil || c.Engine.Rests() != want {
			t.Errorf("%q: %s, %v; want %s", body, c.Engine.Rests(), err, want)
		}
	}
	for _, v := range []string{"5s", "soon", "0s"} {
		if _, err := parseMachine("machine.toml", []byte("[engine]\nrest_after = \""+v+"\"\n")); err == nil || !strings.Contains(err.Error(), `engine.rest_after "`+v+`"`) {
			t.Errorf("rest_after = %q: %v, want it refused by name", v, err)
		}
	}
}

// [engine] silence_read is how long a working agent goes unheard before it
// is read: two minutes unset, a time of 10s or more, off for none; anything
// else refused, naming the key.
//
// What it costs when this fails: a typo turns the read off, and an agent
// that hung reads as working.
func TestTheSilenceReadIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]time.Duration{
		"":                                   2 * time.Minute,
		"[engine]\nsilence_read = \"5m\"\n":  5 * time.Minute,
		"[engine]\nsilence_read = \"off\"\n": 0,
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if got := c.Engine.SilenceReads(); err != nil || got != want {
			t.Errorf("%q: %s %v, want %s", body, got, err, want)
		}
	}
	for _, v := range []string{"5s", "never", "0", "10500ms"} {
		body := "[engine]\nsilence_read = \"" + v + "\"\n"
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), `engine.silence_read "`+v+`"`) {
			t.Errorf("%q: %v, want it refused", body, err)
		}
	}
}

// [engine] audit_read is the time between a fleet's audits: six hours
// unset, a time of a minute or more, off for none; anything else refused,
// naming the key.
//
// What it costs when this fails: a typo turns the audit off, and its count
// of zero is read as no event lost.
func TestTheAuditReadIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]time.Duration{
		"":                                 6 * time.Hour,
		"[engine]\naudit_read = \"1h\"\n":  time.Hour,
		"[engine]\naudit_read = \"off\"\n": 0,
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if got := c.Engine.AuditReads(); err != nil || got != want {
			t.Errorf("%q: %s %v, want %s", body, got, err, want)
		}
	}
	for _, v := range []string{"5s", "never", "0", "10500ms"} {
		body := "[engine]\naudit_read = \"" + v + "\"\n"
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), `engine.audit_read "`+v+`"`) {
			t.Errorf("%q: %v, want it refused", body, err)
		}
	}
}

// [engine] http_hook is off unless a person names a port, and a port no
// program of a person's may take, or that is none, is refused by its key.
//
// What it costs when this fails: the Engine listens on a port nobody asked
// for, or a mistyped one turns the option off without a word.
func TestTheHTTPHookIsOffUnlessAPortIsNamed(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]int{"": 0, "[engine]\n": 0, "[engine]\nhttp_hook = 48417\n": 48417} {
		c, err := parseMachine("machine.toml", []byte(body))
		if err != nil || c.Engine.HTTPHookPort() != want {
			t.Errorf("%q: port %d, %v, want %d", body, c.Engine.HTTPHookPort(), err, want)
		}
	}
	for _, port := range []string{"0", "-1", "80", "65536"} {
		if _, err := parseMachine("machine.toml", []byte("[engine]\nhttp_hook = "+port+"\n")); err == nil || !strings.Contains(err.Error(), "engine.http_hook") {
			t.Errorf("http_hook = %s: %v, want engine.http_hook refused", port, err)
		}
	}
}
