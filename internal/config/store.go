package config

// The config's seam: the hash a start records, where its config is kept, and what
// changed since.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EnvVar carries the hash into the session, in the settings file's env, so
// the binding records it at SessionStart.
const EnvVar = "SKEIN_CONFIG"

// ErrNotStarted is an agent no start recorded a config for: unread, never
// "the same".
var ErrNotStarted = errors.New("no start recorded a config")

func marshal(v any) ([]byte, error) { return json.Marshal(v) }

var hashOK = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Record keeps e as the config project's agent was started with, under
// its hash, with the names of the flags the runtime passed, where it says
// them (G-052): a row of the fleet's database, kept by the Engine. A name is
// never a value (R6), and a word that is not a flag's name is refused. The
// start calls it, before the launch.
func Record(ctx context.Context, d paths.Dirs, e Effective, flags ...string) error {
	name := e.Agent
	if name == "" {
		return errors.New("an instance's config is recorded under its own name, which run gives it")
	}
	for _, f := range flags {
		if !flagOK.MatchString(f) {
			return fmt.Errorf("%q is not a flag's name, and a start keeps names alone", f)
		}
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return put(ctx, d, spec.ConfigRow{Project: e.Project, Agent: name, Kind: spec.ConfigEffective, Key: e.Hash, Body: b,
		At: time.Now().UTC(), Started: true, Flags: flags})
}

// flagOK is a flag's name: a dash or two and a lowercase word, with no
// room for a value.
var flagOK = regexp.MustCompile(`^--?[a-z][a-z0-9-]*$`)

// Started is the config project's agent was last started with.
// ErrNotStarted where no start kept one; any other error is unread.
func Started(ctx context.Context, d paths.Dirs, project, agent string) (Effective, error) {
	c, err := kept(ctx, d, project, agent, "", "")
	if errors.Is(err, spec.ErrNoConfig) {
		return Effective{}, fmt.Errorf("%w for %s: nothing started it through skein yet", ErrNotStarted, agent)
	}
	if err != nil {
		return Effective{}, err
	}
	return effectiveOf(c.Key, c.Body)
}

// Stored is the config kept under hash for project's agent.
func Stored(ctx context.Context, d paths.Dirs, project, agent, hash string) (Effective, error) {
	if !hashOK.MatchString(hash) {
		return Effective{}, fmt.Errorf("%q is not a config hash", hash)
	}
	c, err := kept(ctx, d, project, agent, spec.ConfigEffective, hash)
	if err != nil {
		return Effective{}, err
	}
	return effectiveOf(hash, c.Body)
}

// effectiveOf is the config b holds, kept under hash.
func effectiveOf(hash string, b []byte) (Effective, error) {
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

func applies(field string) string {
	switch field {
	case keyIdle, keyParkAfter, keyIdleNotice, keyContextWarn, keyContextWindow, keyAskMode:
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
		{keyRemote, fmt.Sprint(e.RemoteControl)},
		{keyStartPrompt, e.StartPrompt},
		{keyChrome, triText(e.Chrome)},
		{keyLauncher, e.Launcher},
		{keyStart, e.Start},
		{keyInbound, e.Inbound},
		{keyAskMode, e.AskMode},
		{keyMessageMax, num(e.MessageMax)},
		{keyMessageWindow, e.MessageWindow},
		{keyMessageCeiling, num(e.MessageCeiling)},
		{keyMax, num(e.Limits.KindMax)},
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
		if f.Name == keyLauncher || f.Name == keyStart || f.Name == keyMCPStrict || f.Name == keyAskMode {
			continue // unset is the project's launcher, auto, strict, or the state's ask mode: never Claude's
		}
		if f.Value == "" && ok {
			out = append(out, f.Name)
		}
	}
	return out
}
