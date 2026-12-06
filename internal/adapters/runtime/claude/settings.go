package claude

// Claude's own settings that skein builds on, read from each home's
// settings.json and never written, since skein calls what Claude already
// does rather than building it again: skein reports them in
// doctor and changes none. Read 2026-10-20 at
// code.claude.com/docs/en/settings-reference.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// MaxSettings is the most read of one settings.json.
const MaxSettings = 1 << 20

// Settings are the keys skein reads. A key the file does not set is nil:
// Claude's default holds, which Defaults names.
type Settings struct {
	// AutoContinue is autoContinueAtUsageLimit: Claude continues a task
	// after a usage limit resets (v2.1.234, on by default).
	AutoContinue *bool `json:"autoContinueAtUsageLimit"`
	// InputNeededPush and AgentPush are Remote Control's two push
	// switches: "when Claude is waiting on you", and "when it decides to".
	InputNeededPush *bool `json:"inputNeededNotifEnabled"`
	AgentPush       *bool `json:"agentPushNotifEnabled"`
	// RemoteControlAtStartup and DisableRemoteControl are Remote Control's.
	RemoteControlAtStartup *bool `json:"remoteControlAtStartup"`
	DisableRemoteControl   *bool `json:"disableRemoteControl"`
	// SkipDangerousPrompt is skipDangerousModePermissionPrompt: the home
	// has accepted the bypass permissions disclaimer.
	SkipDangerousPrompt *bool `json:"skipDangerousModePermissionPrompt"`
	// CleanupDays is cleanupPeriodDays, how long transcripts are kept: how
	// far back the view's history reaches. 30 by default.
	CleanupDays *int `json:"cleanupPeriodDays"`
	// AutoCompact and AutoCompactWindow are compaction's.
	AutoCompact       *bool           `json:"autoCompactEnabled"`
	AutoCompactWindow json.RawMessage `json:"autoCompactWindow"`
	// CompactWindowEnv is CLAUDE_CODE_AUTO_COMPACT_WINDOW in the settings'
	// env, which overrides the window.
	Env struct {
		CompactWindow *string `json:"CLAUDE_CODE_AUTO_COMPACT_WINDOW"`
	} `json:"env"`
}

// ErrNoSettings is a home with no settings.json: every default holds.
var ErrNoSettings = errors.New("no settings.json")

// ReadSettings reads home's settings.json, the only file of the home it
// opens: never .credentials.json, never .claude.json.
func ReadSettings(home string) (Settings, error) {
	b, err := readNoWait(filepath.Join(home, "settings.json"), MaxSettings)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Settings{}, ErrNoSettings
	case errors.Is(err, nowait.ErrOverCap):
		return Settings{}, fmt.Errorf("settings.json is more than %d bytes", MaxSettings)
	case err != nil:
		return Settings{}, err
	}
	return ParseSettings(b)
}

// ParseSettings is settings.json's bytes. A key of another type is an
// error for the whole file: doctor says the file does not read, rather
// than guess one key.
func ParseSettings(b []byte) (Settings, error) {
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// A Setting is one line of doctor's report: spec's.
type Setting = spec.Setting

// Report is s as doctor prints it, in a fixed order.
func (s Settings) Report() []Setting {
	b := func(key string, v *bool, def bool) Setting {
		if v == nil {
			return Setting{Key: key, Value: onOff(def), Default: true}
		}
		return Setting{Key: key, Value: onOff(*v)}
	}
	out := []Setting{
		b("autoContinueAtUsageLimit", s.AutoContinue, true),
		b("inputNeededNotifEnabled", s.InputNeededPush, false),
		b("agentPushNotifEnabled", s.AgentPush, false),
		b("remoteControlAtStartup", s.RemoteControlAtStartup, false),
		b("disableRemoteControl", s.DisableRemoteControl, false),
	}
	if s.CleanupDays == nil {
		out = append(out, Setting{Key: "cleanupPeriodDays", Value: "30", Default: true})
	} else {
		out = append(out, Setting{Key: "cleanupPeriodDays", Value: fmt.Sprint(*s.CleanupDays)})
	}
	out = append(out, b("autoCompactEnabled", s.AutoCompact, true))
	if len(s.AutoCompactWindow) == 0 {
		out = append(out, Setting{Key: "autoCompactWindow", Value: "auto", Default: true})
	} else {
		out = append(out, Setting{Key: "autoCompactWindow", Value: cut(string(s.AutoCompactWindow), 40)})
	}
	if s.Env.CompactWindow != nil {
		out = append(out, Setting{Key: "env.CLAUDE_CODE_AUTO_COMPACT_WINDOW", Value: cut(*s.Env.CompactWindow, 40)})
	}
	return out
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}
