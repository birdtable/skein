package claude

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// doctor's settings: what a home's settings.json sets, and Claude's default
// for what it does not; a home with none is every default; a file that does
// not read is an error; a bigger file than any person writes is refused.
// The credentials beside it are never opened: a planted one with no read
// permission does not fail the read.
func TestTheSettingsAreReadNeverWritten(t *testing.T) {
	home := t.TempDir()
	if _, err := ReadSettings(home); !errors.Is(err, ErrNoSettings) {
		t.Errorf("no file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, ".credentials.json"), []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(home, "settings.json")
	body := `{"autoContinueAtUsageLimit": false, "cleanupPeriodDays": 60, "autoCompactWindow": 400000, "agentPushNotifEnabled": true, "env": {"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "200k"}, "unknown": [1]}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(p)
	s, err := ReadSettings(home)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range s.Report() {
		l := r.Key + "=" + r.Value
		if r.Default {
			l += "*"
		}
		lines = append(lines, l)
	}
	want := "autoContinueAtUsageLimit=off inputNeededNotifEnabled=off* agentPushNotifEnabled=on remoteControlAtStartup=off* disableRemoteControl=off* cleanupPeriodDays=60 autoCompactEnabled=on* autoCompactWindow=400000 env.CLAUDE_CODE_AUTO_COMPACT_WINDOW=200k"
	if got := strings.Join(lines, " "); got != want {
		t.Errorf("\n%s\nwant\n%s", got, want)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Error("the settings were written")
	}
	if err := os.WriteFile(p, []byte(`{"cleanupPeriodDays": "sixty"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSettings(home); err == nil {
		t.Error("a retyped key read")
	}
	if err := os.WriteFile(p, []byte(`{"x":"`+strings.Repeat("a", MaxSettings)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSettings(home); err == nil {
		t.Error("an oversized file read")
	}
	if got := (Settings{}).Report(); len(got) != 8 || !got[0].Default {
		t.Errorf("defaults: %+v", got)
	}
}

// FuzzParseSettings: whatever settings.json holds, a report or an error.
func FuzzParseSettings(f *testing.F) {
	f.Add([]byte(`{"autoContinueAtUsageLimit": true, "autoCompactWindow": "auto", "env": {}}`))
	f.Add([]byte(`{"env": {"CLAUDE_CODE_AUTO_COMPACT_WINDOW": 5}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := ParseSettings(b)
		if err != nil {
			return
		}
		for _, r := range s.Report() {
			if len(r.Value) > 40 {
				t.Fatalf("%s is %d bytes", r.Key, len(r.Value))
			}
		}
	})
}

// settingsGolden is the --settings document a start writes for a fixture
// agent: cross_session_inbound = accept, its allow and deny rules, its env,
// Remote Control off and a strict MCP set.
var settingsGolden = filepath.Join("testdata", "settings.golden.json")

// A start's --settings document is Claude's settings JSON, as the golden
// holds it for a fixture agent with cross_session_inbound = accept and its
// allow and deny rules; with the key unset the document carries no
// crossSessionInbound, so Claude's own default holds.
// SKEIN_GOLDEN=write rewrites the golden.
//
// What it costs when this fails: an agent the roster holds to accept, hold
// or refuse other sessions' messages runs on Claude's default, or a key
// Claude does not read is written into every start.
func TestSettings(t *testing.T) {
	s := SettingsSpec{
		Allow:   []string{"Bash(make check)", "Bash(git push:*)"},
		Deny:    []string{"Bash(git push --force:*)", "Bash(rm -rf:*)"},
		Env:     map[string]string{"SKEIN_AGENT": "builder-2", "SKEIN_PROJECT": "acme"},
		Inbound: "accept", StrictMCP: true,
	}
	got, err := SettingsFile(s)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(settingsGolden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(settingsGolden)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("the --settings document differs from %s:\n%s\nwant:\n%s", settingsGolden, got, want)
	}

	s.Inbound = ""
	unset, err := SettingsFile(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(unset), "crossSessionInbound") {
		t.Errorf("with cross_session_inbound unset the document still names it:\n%s", unset)
	}
}
