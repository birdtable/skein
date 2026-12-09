package config

// The config's seam: the hash a start records, where its config is kept, and what
// changed since.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// EnvVar carries the hash into the session, in the settings file's env, so
// the binding records it at SessionStart.
const EnvVar = "SKEIN_CONFIG"

// ErrNotStarted is an agent no start recorded a config for: unread, never
// "the same".
var ErrNotStarted = errors.New("no start recorded a config")

func marshal(v any) ([]byte, error) { return json.Marshal(v) }

var hashOK = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Dir is where project's agent's configs are kept:
// <state>/<project>/agents/<agent>/config, in d's state folder.
func Dir(d paths.Dirs, project, agent string) (string, error) {
	p, err := d.Binding(project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "config"), nil
}

// Record keeps e as config/<hash>.json and marks it the one the agent was
// started with, in config/started: its first line the hash, and a second,
// "flags" and the names of the flags the runtime passed, where it says them
// (G-052). A name is never a value (R6), and a word that is not a flag's
// name is refused. The start calls it, before the launch.
func Record(d paths.Dirs, e Effective, flags ...string) error {
	name := e.Agent
	if name == "" {
		return errors.New("an instance's config is recorded under its own name, which run gives it")
	}
	for _, f := range flags {
		if !flagOK.MatchString(f) {
			return fmt.Errorf("%q is not a flag's name, and the started file holds names alone", f)
		}
	}
	dir, err := Dir(d, e.Project, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	if err := write.File(filepath.Join(dir, e.Hash+".json"), append(b, '\n'), write.Mode(0o600)); err != nil {
		return err
	}
	started := e.Hash + "\n"
	if len(flags) > 0 {
		started += "flags " + strings.Join(flags, " ") + "\n"
	}
	return write.File(filepath.Join(dir, "started"), []byte(started), write.Mode(0o600))
}

// flagOK is a flag's name: a dash or two and a lowercase word, with no
// room for a value.
var flagOK = regexp.MustCompile(`^--?[a-z][a-z0-9-]*$`)

// StartedHash is the hash a started file's bytes name: its first line.
func StartedHash(b []byte) string {
	first, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(first)
}

// Started is the config project's agent was last started with.
func Started(d paths.Dirs, project, agent string) (Effective, error) {
	dir, err := Dir(d, project, agent)
	if err != nil {
		return Effective{}, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "started")) //nolint:gosec // skein's own state folder
	if errors.Is(err, fs.ErrNotExist) {
		return Effective{}, fmt.Errorf("%w for %s: nothing started it through skein yet", ErrNotStarted, agent)
	}
	if err != nil {
		return Effective{}, err
	}
	return Stored(d, project, agent, StartedHash(b))
}

// Stored is the config kept under hash for project's agent.
func Stored(d paths.Dirs, project, agent, hash string) (Effective, error) {
	if !hashOK.MatchString(hash) {
		return Effective{}, fmt.Errorf("%q is not a config hash", hash)
	}
	dir, err := Dir(d, project, agent)
	if err != nil {
		return Effective{}, err
	}
	b, err := os.ReadFile(filepath.Join(dir, hash+".json")) //nolint:gosec // skein's own state folder
	if err != nil {
		return Effective{}, err
	}
	var e Effective
	if err := json.Unmarshal(b, &e); err != nil {
		return Effective{}, fmt.Errorf("config %s: %w", hash, err)
	}
	if e.Schema != Schema {
		return Effective{}, fmt.Errorf("config %s is schema %d, and this build reads %d", hash, e.Schema, Schema)
	}
	return e, nil
}

// A Change is one field that differs between two configs, and what it
// takes for Claude to apply it.
type Change struct {
	Field   string `json:"field"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Applies string `json:"applies"`
}

// What a change takes. Anything not shown live there is
// a restart, which is the safe side.
const (
	NextCompaction = "next compaction"
	RestartResume  = "restart, resume"
	RestartFresh   = "restart, fresh"
	// RestartAccount is account's: the new licence starts with the next
	// start, at a clean stand-down.
	RestartAccount = "restart at a clean stand-down, on the new account (the conversation follows the resume rule)"
	NextPlan       = "the next plan"
	// NextRound is idle_timeout's and park_after's: the reconcile reads them
	// each round.
	NextRound = "next round"
	// NextStart is resume_max's: the start's rule reads it as the agent comes up.
	NextStart = "next start"
)

// Diff is every field that differs from old to now, in config show's order.
func Diff(old, now Effective) []Change {
	var out []Change
	o, n := Fields(old), Fields(now)
	// by name: env has a field per variable, so the two lists can differ in length
	was := make(map[string]string, len(o))
	for _, f := range o {
		was[f.Name] = f.Value
	}
	seen := make(map[string]bool, len(n))
	for _, f := range n {
		seen[f.Name] = true
		if old, ok := was[f.Name]; ok && old == f.Value {
			continue
		}
		out = append(out, Change{Field: f.Name, Old: was[f.Name], New: f.Value, Applies: applies(f.Name)})
	}
	for _, f := range o {
		if !seen[f.Name] {
			out = append(out, Change{Field: f.Name, Old: f.Value, Applies: applies(f.Name)})
		}
	}
	return out
}

// Unacted are the keys that are resolved, hashed and shown, and that nothing
// acts on, each with its register id: a change to one takes nothing.
// None now: resume_max is read by the start's resume-or-fresh rule.
var Unacted = map[string]string{keyWakeWindow: "G-534"}

// NothingYet is what a change to an Unacted key takes.
func NothingYet(field string) string { return "nothing: not acted on (" + Unacted[field] + ")" }

func applies(field string) string {
	if _, ok := Unacted[field]; ok {
		return NothingYet(field)
	}
	switch field {
	case keyIdle, keyParkAfter, keyIdleNotice, keyContextWarn, keyContextWindow:
		return NextRound
	case keyResumeMax, keyAccountResume, keyAccountDialog:
		return NextStart
	case keySummary, "instructions":
		return NextCompaction
	case keyModel, keyKind:
		return RestartFresh
	case keyStart:
		return NextPlan
	case keyAccount:
		return RestartAccount
	}
	return RestartResume
}

// A Field is one row of config show: its name and its value as text.
type Field struct {
	Name  string
	Value string
}

// Fields are e's values in config show's order, each as text, "" for
// unset. Diff compares them, so a field shown is a field compared.
func Fields(e Effective) []Field {
	num := func(n int) string {
		if n == 0 {
			return ""
		}
		return Thousands(n)
	}
	list := func(l []string) string { return strings.Join(l, ", ") }
	mcp := "(Claude's own)"
	if e.MCP != nil {
		mcp = list(e.MCP)
		if mcp == "" {
			mcp = "(none)"
		}
	}
	enabled, skills := list(e.PluginsEnabled), list(e.SkillsEnabled)
	if e.PluginsEnabled != nil && len(e.PluginsEnabled) == 0 {
		enabled = "(none)"
	}
	if e.SkillsEnabled != nil && len(e.SkillsEnabled) == 0 {
		skills = "(none)"
	}
	ins := make([]string, len(e.Instructions))
	for i, in := range e.Instructions {
		d := in.Digest
		if len(d) > 7 {
			d = d[:7]
		}
		ins[i] = in.Path + "@" + d
	}
	fs := []Field{
		{keyKind, e.Kind},
		{keySummary, e.Summary},
		{keyModel, e.Model},
		{keyEffort, e.Effort},
		{keyContext, num(e.Context)},
		{keyContextMax, num(e.ContextMax)},
		{keyResumeMax, num(e.ResumeMax)},
		{"subagent_model", e.SubagentModel},
		{keyMode, e.Mode},
		{keyAllow, list(e.Allow)},
		{"deny", list(e.Deny)},
		{keyMCP, mcp},
		{keyMCPStrict, triText(e.MCPStrict)},
		{"mcp_deny", list(e.MCPDeny)},
		{"add_dirs", list(e.AddDirs)},
		{"plugins", list(e.Plugins)},
		{keyPluginsEnabled, enabled},
		{keySkillsEnabled, skills},
		{keyClaudeAISkills, triText(e.ClaudeAISkills)},
		{"account", e.Account},
		{keyAccountResume, boolText(e.AccountResume)},
		{keyAccountDialog, e.AccountDialog},
		{"priority", num(e.Priority)},
		{keyIdle, e.IdleTimeout},
		{keyParkAfter, e.ParkAfter},
		{keyIdleNotice, e.IdleNoticeAfter},
		{keyContextWarn, num(e.WarnShare())},
		{keyContextWindow, strings.TrimSuffix(e.RiseWindow().String(), "0s")},
		{keyWakeWindow, e.WakeWindow},
		{keyRemote, fmt.Sprint(e.RemoteControl)},
		{keyStartPrompt, e.StartPrompt},
		{keyChrome, triText(e.Chrome)},
		{keyLauncher, e.Launcher},
		{keyStart, e.Start},
		{keyInbound, e.Inbound},
		{keyMessageMax, num(e.MessageMax)},
		{keyMax, num(e.Limits.KindMax)},
		{keyTTL, e.Limits.TTL},
		{keyWorktree, boolText(e.Limits.Worktree)},
		{"cap", num(e.Limits.Cap)},
		{"instructions", list(ins)},
		{keyRuntime, e.Runtime},
		{"skein", e.Skein},
	}
	// one row per variable, so config show names the file each came from
	// and a diff names the variable that changed
	for _, name := range sortedKeys(e.Env) {
		v := e.Env[name]
		if v == "" {
			v = `""`
		}
		fs = append(fs, Field{keyEnv + "." + name, v})
	}
	return fs
}

// triText is a setting that may be unset: "" for unset, else true or false.
func triText(b *bool) string {
	if b == nil {
		return ""
	}
	return fmt.Sprint(*b)
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return ""
}

// Unset are the keys no level set, which Claude's own defaults hold.
func Unset(e Effective) []string {
	var out []string
	for _, f := range Fields(e) {
		def, ok := keyNamed(f.Name)
		if ok && e.Agent != "" && slices.Equal(def.levels, kOnly) && f.Name != keySummary {
			continue // a throwaway's own: no roster agent has one
		}
		if f.Name == keyLauncher || f.Name == keyStart || f.Name == keyMCPStrict {
			continue // unset is the project's launcher, auto, or strict: never Claude's
		}
		if f.Value == "" && ok {
			out = append(out, f.Name)
		}
	}
	return out
}
