package claude

// plugins_enabled, the roster's allow-list of plugins (G-528, #423): a
// config home enables plugins on its own, and each adds to every session's
// context. enabledPlugins in a launch's settings file wins over the
// person's own for each id it names, and an id it leaves out keeps theirs,
// so an allow-list is written as every plugin Claude knows: the named ones
// true, every other one false. Read 2026-12-06 at
// code.claude.com/docs/en/settings-reference.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"

	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keyEnabledPlugins is Claude's settings key for which plugins load.
const keyEnabledPlugins = "enabledPlugins"

// MaxInstalled is the most read of one installed_plugins.json.
const MaxInstalled = 4 << 20

// KnownPlugins are the plugin ids Claude knows for a session in home with
// its folder at dir, sorted, each once: installed in the home
// (plugins/installed_plugins.json), and named in the enabledPlugins of the
// home's settings.json and of the folder's .claude/settings.json and
// .claude/settings.local.json. A file that is not there names none. One
// that is there and does not read is an error, and there is no list: a
// plugin skein can't read is never written off, nor a list it half read
// (R5).
func KnownPlugins(home, dir string) ([]string, error) {
	if home == "" {
		return nil, errors.New("its config home is unread")
	}
	known := map[string]bool{}
	type source struct {
		path, key string
		limit     int64
	}
	files := []source{
		{filepath.Join(home, "plugins", "installed_plugins.json"), "plugins", MaxInstalled},
		{filepath.Join(home, "settings.json"), keyEnabledPlugins, MaxSettings},
	}
	if dir != "" {
		files = append(files, source{filepath.Join(dir, ".claude", "settings.json"), keyEnabledPlugins, MaxSettings},
			source{filepath.Join(dir, ".claude", "settings.local.json"), keyEnabledPlugins, MaxSettings})
	}
	for _, f := range files {
		b, err := readNoWait(f.path, f.limit)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case errors.Is(err, nowait.ErrOverCap):
			return nil, fmt.Errorf("%s is more than %d bytes", f.path, f.limit)
		case err != nil:
			return nil, err
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", f.path, err)
		}
		raw, ok := doc[f.key]
		if !ok {
			continue
		}
		var ids map[string]json.RawMessage // an id's value is Claude's: only the ids are read; null is none
		if err := json.Unmarshal(raw, &ids); err != nil {
			return nil, fmt.Errorf("%s: %s is not a table of plugin ids: %w", f.path, f.key, err)
		}
		for id := range ids {
			known[id] = true
		}
	}
	return slices.Sorted(maps.Keys(known)), nil
}

// enablePlugins adds s's enabledPlugins to out, a settings file's keys:
// each id plugins_enabled names true, every other id Claude knows false.
// Unset, it adds nothing. Where the known ids can't be read it adds nothing
// and says why, wrapping spec.ErrUnread.
func enablePlugins(out map[string]any, s SettingsSpec) error {
	if s.PluginsEnabled == nil {
		return nil
	}
	known, err := KnownPlugins(s.Home, s.Dir)
	if err != nil {
		return fmt.Errorf("plugins_enabled wrote no enabledPlugins, so every plugin the home enables loads: the plugins Claude knows are %w: %w", spec.ErrUnread, err)
	}
	on := make(map[string]bool, len(known)+len(s.PluginsEnabled))
	for _, id := range known {
		on[id] = false
	}
	for _, id := range s.PluginsEnabled {
		on[id] = true
	}
	out[keyEnabledPlugins] = on
	return nil
}
