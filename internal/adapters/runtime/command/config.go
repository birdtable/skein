package command

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The keys of the [runtime.command] table. None is in keyclass.Security: a
// command's argv is the project's own, and the guards that hold a session
// are the roster's, never this table's.
const (
	KeyArgv   = "argv"
	KeyDir    = "dir"
	KeyStream = "stream"
	KeyMap    = "map"
)

// StreamJSONL is the one stream format read today: a JSON object a line.
const StreamJSONL = "jsonl"

// Keys are the keys of the table, in the order a file reads best.
func Keys() []string { return []string{KeyArgv, KeyDir, KeyStream, KeyMap} }

// A Config is a [runtime.command] table read: the command to run, where, the
// format of the stream it prints and, for each key the CLI's lines carry, the
// skein event kind it stands for.
type Config struct {
	Argv   []string
	Dir    string
	Stream string
	Map    map[string]string
}

// Parse reads block, a [runtime.command] table as TOML decoded it. A key of
// the table's it does not know is a warning that names the nearest key
// ("Did you mean"), read past, so a file written for a newer skein still
// reads, and the table is still taken (#1780); a known key of the wrong type,
// a stream it cannot read or a table with no argv is an error, and the Config
// is then not to be run. An unknown key that is, or is a near miss of, a
// security-class key is an error too (keyclass.Refused): a guard ignored in
// silence is the dangerous failure (R9). Both lists are in key order.
func Parse(block map[string]any) (c Config, errs, warns []spec.BlockFinding) {
	names := make([]string, 0, len(block))
	for k := range block {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		if !slices.Contains(Keys(), k) {
			near := nearest.Name(k, Keys())
			msg := "no such key; the table holds " + strings.Join(Keys(), ", ")
			if near != "" {
				msg += ". Did you mean " + near + "?"
			}
			f := spec.BlockFinding{Key: k, Expected: msg}
			if keyclass.Refused([]string{"runtime", "command", k}, near) {
				errs = append(errs, f)
			} else {
				warns = append(warns, f)
			}
			continue
		}
		if f, ok := c.take(k, block[k]); !ok {
			errs = append(errs, f)
		}
	}
	if len(c.Argv) == 0 && !slices.ContainsFunc(errs, func(f spec.BlockFinding) bool { return f.Key == KeyArgv }) {
		errs = append(errs, spec.BlockFinding{Key: KeyArgv, Expected: "a command needs its argv, a list of strings"})
	}
	if c.Stream == "" {
		c.Stream = StreamJSONL
	}
	return c, errs, warns
}

// take reads one known key into c, and says what it expected where v is not it.
func (c *Config) take(k string, v any) (spec.BlockFinding, bool) {
	var why string
	switch k {
	case KeyArgv:
		why = c.takeArgv(v)
	case KeyDir:
		s, ok := v.(string)
		if !ok || s == "" {
			why = fmt.Sprintf("a folder, as a string, not %T", v)
		}
		c.Dir = s
	case KeyStream:
		why = c.takeStream(v)
	case KeyMap:
		if f, ok := c.takeMap(v); !ok {
			return f, false
		}
	}
	return spec.BlockFinding{Key: k, Expected: why}, why == ""
}

func (c *Config) takeArgv(v any) string {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		return fmt.Sprintf("a list of strings, at least one, not %T", v)
	}
	for _, e := range l {
		s, ok := e.(string)
		if !ok || s == "" {
			return "a list of non-empty strings"
		}
		c.Argv = append(c.Argv, s)
	}
	return ""
}

func (c *Config) takeStream(v any) string {
	s, ok := v.(string)
	if !ok {
		return fmt.Sprintf("a stream format, %q, not %T", StreamJSONL, v)
	}
	if s != StreamJSONL {
		msg := fmt.Sprintf("%q is not a stream format read here; it reads %q", s, StreamJSONL)
		if near := nearest.Name(s, []string{StreamJSONL}); near != "" {
			msg += ". Did you mean " + near + "?"
		}
		return msg
	}
	c.Stream = s
	return ""
}

func (c *Config) takeMap(v any) (spec.BlockFinding, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return spec.BlockFinding{Key: KeyMap, Expected: fmt.Sprintf("a table of the CLI's keys to skein's event kinds, not %T", v)}, false
	}
	c.Map = map[string]string{}
	for _, from := range slices.Sorted(maps.Keys(m)) {
		to, ok := m[from].(string)
		if !ok || to == "" {
			return spec.BlockFinding{Key: KeyMap + "." + from, Expected: "an event kind, as a string"}, false
		}
		c.Map[from] = to
	}
	return spec.BlockFinding{}, true
}
