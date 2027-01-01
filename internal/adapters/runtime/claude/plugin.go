package claude

// skein's Claude plugin: the folder passed with --plugin-dir to every
// session skein starts, written from the core's spec.PluginSpec (#947). Its
// hooks.json is the same for every agent of every project (T-3), so nothing
// in it names one: who the session is comes from SKEIN_* in its environment
// (D1). setup writes it, after showing the plan (R1); PluginFiles is what it
// writes.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// PluginName is the plugin's name in its manifest.
const PluginName = "skein"

// Plugin is spec.PluginWriter: Claude's plugin folder, its hooks.json in
// exec form and its skills as SKILL.md files.
type Plugin struct{}

var _ spec.PluginWriter = Plugin{}

// refuses is onFailure's value for a hook that fails closed: what it could
// not answer is refused, as an exit 2 is.
const refuses = "block"

type handler struct {
	Type        string            `json:"type"`
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	URL         string            `json:"url,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	AllowedEnv  []string          `json:"allowedEnvVars,omitempty"`
	Timeout     int               `json:"timeout"`
	OnFailure   string            `json:"onFailure,omitempty"`
	AsyncRewake bool              `json:"asyncRewake,omitempty"`
}

type group struct {
	Matcher string    `json:"matcher,omitempty"`
	Hooks   []handler `json:"hooks"`
}

type hooksFile struct {
	Description string             `json:"description"`
	Hooks       map[string][]group `json:"hooks"`
}

// HooksJSON is the plugin's hooks/hooks.json for s, whose programs must be
// absolute: an exec-form hook spawns its command with no shell (hooks, Exec
// form). Each entry runs `<program> hook claude <event> [word]`, program
// being s.Small where there is one and the entry is not skein's own, within its
// budget; an entry s.Rewake names wakes the idle session (asyncRewake); and
// each closed guard is a PreToolUse entry on its tools with Claude's own
// switch, onFailure "block" (v2.1.295+), so a hook that can't start, times
// out or exits with anything but 0 or 2 does what exit 2 does (R9). No other
// entry carries it (T-14). The plain PreToolUse entry leaves out the tools a
// closed guard is asked about (everyToolBut), whose entry records the step
// as the plain one would, so a tool call starts one hook process. With s.HTTP
// set it starts none: each PreToolUse entry is an http hook to the Engine,
// which carries the session's token by its variable's name and onFailure
// "block", the plain entry's too, so a tool call the Engine does not answer
// is refused; every other entry stays a command.
func HooksJSON(s spec.PluginSpec) ([]byte, error) {
	if !filepath.IsAbs(s.Program) {
		return nil, fmt.Errorf("the plugin runs skein by an absolute path, and %q is not one", s.Program)
	}
	if s.Small != "" && !filepath.IsAbs(s.Small) {
		return nil, fmt.Errorf("the plugin runs the hook program by an absolute path, and %q is not one", s.Small)
	}
	if s.Budget == nil {
		return nil, errors.New("the plugin's spec gives no budget for its entries")
	}
	h := hooksFile{Description: "skein: record each event, brief the session, and hold the phase's gates", Hooks: map[string][]group{}}
	run := func(args ...string) handler {
		word := ""
		if len(args) > 1 {
			word = args[1]
		}
		if s.HTTP != nil && args[0] == eventPreToolUse {
			return handler{Type: "http", URL: strings.Join(append([]string{s.HTTP.URL}, args...), "/"), Timeout: s.Budget(args[0], word),
				Headers: map[string]string{"Authorization": "Bearer $" + s.HTTP.TokenVar}, AllowedEnv: []string{s.HTTP.TokenVar}, OnFailure: refuses}
		}
		program := s.Program
		if s.Small != "" && (s.Own == nil || !s.Own(args[0], word)) {
			program = s.Small
		}
		return handler{Type: "command", Command: program, Args: append([]string{"hook", binary}, args...), Timeout: s.Budget(args[0], word)}
	}
	for _, ev := range s.Events {
		g := group{Hooks: []handler{run(ev)}}
		if word, ok := s.Rewake[ev]; ok {
			if word == "" {
				g.Hooks[0].AsyncRewake = true
			} else {
				w := run(ev, word)
				w.AsyncRewake = true
				g.Hooks = append(g.Hooks, w)
			}
		}
		if ev == eventPreToolUse {
			g.Matcher = everyToolBut(s.Closed)
		}
		h.Hooks[ev] = []group{g}
	}
	for _, word := range sortedKeys(s.Closed) {
		c := run(eventPreToolUse, word)
		c.OnFailure = refuses
		h.Hooks[eventPreToolUse] = append(h.Hooks[eventPreToolUse], group{Matcher: s.Closed[word], Hooks: []handler{c}})
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(h); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// PluginFiles are the plugin folder's files for s, by path inside it: the
// hooks, the manifest with the hook contract, and a SKILL.md per skill.
func (Plugin) PluginFiles(s spec.PluginSpec) (map[string][]byte, error) {
	hooks, err := HooksJSON(s)
	if err != nil {
		return nil, err
	}
	manifest := []byte(`{
  "name": "` + PluginName + `",
  "description": "skein's hooks for the sessions it starts: the hook events, the brief and the guards",
  "hookContract": ` + strconv.Itoa(s.Contract) + `
}
`)
	files := map[string][]byte{"hooks/hooks.json": hooks, ".claude-plugin/plugin.json": manifest}
	for name, text := range s.Skills {
		files["skills/"+name+"/SKILL.md"] = []byte(text)
	}
	return files, nil
}

// WritePlugin writes PluginFiles under dir, each 0600 in 0700 folders.
// setup calls it, but in a dry run, after printing the plan.
func (p Plugin) WritePlugin(dir string, s spec.PluginSpec) error {
	files, err := p.PluginFiles(s)
	if err != nil {
		return err
	}
	for _, rel := range sortedKeys(files) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := write.File(path, files[rel], write.Mode(0o600)); err != nil {
			return err
		}
	}
	return nil
}

// HooksFile is where the hooks are in the plugin at dir.
func (Plugin) HooksFile(dir string) string { return filepath.Join(dir, "hooks", "hooks.json") }

// BinaryIn is the skein a plugin's hooks file runs: the command of the
// session's start, an entry only skein answers, whatever the small hook
// program runs of the others, and the first command in a file without one.
func (Plugin) BinaryIn(hooksJSON []byte) (string, error) {
	var h hooksFile
	if err := json.Unmarshal(hooksJSON, &h); err != nil {
		return "", err
	}
	for _, ev := range append([]string{eventSessionStart}, sortedKeys(h.Hooks)...) {
		for _, g := range h.Hooks[ev] {
			for _, c := range g.Hooks {
				if c.Command != "" {
					return c.Command, nil
				}
			}
		}
	}
	return "", errors.New("the hooks name no command")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// everyToolBut is the matcher of every tool but those closed's entries
// match, sorted: "" (every tool) where there are none. Claude reads a
// matcher with more than letters and | as a regular expression over the
// whole tool name, and a negative lookahead holds there: with
// ^(?!(Bash|Monitor|PowerShell)$) a Bash call ran only the gate's entry and
// a Read only the plain one (claude -p, 2.1.348, by hand: the tests run no
// claude).
func everyToolBut(closed map[string]string) string {
	var tools []string
	for _, word := range sortedKeys(closed) {
		for t := range strings.SplitSeq(closed[word], "|") {
			if t != "" && !slices.Contains(tools, t) {
				tools = append(tools, t)
			}
		}
	}
	if len(tools) == 0 {
		return ""
	}
	slices.Sort(tools)
	return "^(?!(" + strings.Join(tools, "|") + ")$)"
}
