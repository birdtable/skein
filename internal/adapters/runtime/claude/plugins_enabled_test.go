package claude

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// plugins_enabled is an allow-list: each named plugin is written on and
// every other plugin Claude knows off, from the home's installed plugins,
// the home's settings and the folder's own; unset writes nothing, an empty
// list turns every known one off, and a list that can't be read writes
// nothing and says why (G-528, #423, R5).
//
// What it costs when this fails: every session loads every plugin the home
// enables and pays its context, or a plugin the roster left out loads its
// hooks anyway, or a half-read list turns off a plugin nobody named.
func TestPluginsEnabled(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	put(t, filepath.Join(home, "plugins", "installed_plugins.json"), `{"version": 2, "plugins": {"skein@acme": [{"scope": "user"}], "docs@acme": [{"scope": "user"}]}}`)
	put(t, filepath.Join(home, "settings.json"), `{"theme": "dark", "enabledPlugins": {"charts@market": true, "skein@acme": true}}`)
	put(t, filepath.Join(dir, ".claude", "settings.json"), `{"enabledPlugins": {"lint@shop": true}}`)
	put(t, filepath.Join(dir, ".claude", "settings.local.json"), `{"permissions": {}}`)
	enabled := func(s spec.SettingsSpec) (map[string]bool, bool, error) {
		t.Helper()
		b, err := SettingsFile(s)
		var out struct {
			Plugins map[string]bool `json:"enabledPlugins"`
		}
		if jerr := json.Unmarshal(b, &out); jerr != nil {
			t.Fatalf("%v: %s", jerr, b)
		}
		return out.Plugins, strings.Contains(string(b), "enabledPlugins"), err
	}
	got, _, err := enabled(spec.SettingsSpec{PluginsEnabled: []string{"skein@acme"}, Home: home, Dir: dir})
	want := map[string]bool{"skein@acme": true, "docs@acme": false, "charts@market": false, "lint@shop": false}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("an allow-list of one: %v %v, want %v", got, err, want)
	}
	if got, _, err := enabled(spec.SettingsSpec{PluginsEnabled: []string{}, Home: home, Dir: dir}); err != nil || len(got) != 4 || got["skein@acme"] {
		t.Errorf("an empty list turns every known one off: %v %v", got, err)
	}
	if got, _, err := enabled(spec.SettingsSpec{PluginsEnabled: []string{"new@acme"}, Home: t.TempDir()}); err != nil || !reflect.DeepEqual(got, map[string]bool{"new@acme": true}) {
		t.Errorf("a home with no plugin files: %v %v", got, err)
	}
	if _, written, err := enabled(spec.SettingsSpec{Home: home, Dir: dir}); err != nil || written {
		t.Errorf("unset writes no enabledPlugins: %v %v", written, err)
	}
	broken := t.TempDir()
	put(t, filepath.Join(broken, "settings.json"), `{"enabledPlugins": ["skein@acme"]}`)
	for name, s := range map[string]spec.SettingsSpec{
		"a list that does not read": {PluginsEnabled: []string{"skein@acme"}, Home: broken},
		"no config home":            {PluginsEnabled: []string{"skein@acme"}},
	} {
		if _, written, err := enabled(s); written || !errors.Is(err, spec.ErrUnread) || !strings.Contains(err.Error(), "wrote no enabledPlugins") {
			t.Errorf("%s: written %v, %v", name, written, err)
		}
	}
}

// KnownPlugins reads every source and refuses a file that is there and
// does not read, so a value it can't read is never written (R5).
func TestKnownPluginsReadsEachSourceOrNone(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if got, err := KnownPlugins(home, ""); err != nil || len(got) != 0 {
		t.Errorf("no files: %v %v", got, err)
	}
	put(t, filepath.Join(home, "plugins", "installed_plugins.json"), `{"plugins": {"b@m": {}, "a@m": []}}`)
	put(t, filepath.Join(home, "settings.json"), `{"enabledPlugins": null}`)
	if got, err := KnownPlugins(home, ""); err != nil || !reflect.DeepEqual(got, []string{"a@m", "b@m"}) {
		t.Errorf("installed, sorted: %v %v", got, err)
	}
	put(t, filepath.Join(home, "plugins", "installed_plugins.json"), `{"plugins": `)
	if got, err := KnownPlugins(home, ""); err == nil || got != nil {
		t.Errorf("a torn file: %v %v", got, err)
	}
}
