package roster

// What changed between two effective configs, field by field, and what each
// change takes. Fields is config show's list too, so a field shown is a
// field compared.

import (
	"fmt"
	"strings"
)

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
	// set is a list a level may set empty, which is none and not unset.
	set := func(l []string) string {
		if l != nil && len(l) == 0 {
			return "(none)"
		}
		return list(l)
	}
	mcp := "(Claude's own)"
	if e.MCP != nil {
		mcp = set(e.MCP)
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
		{keyPluginsEnabled, set(e.PluginsEnabled)},
		{keySkillsEnabled, set(e.SkillsEnabled)},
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
		if ok && e.Agent != "" && def.KindOnly() && f.Name != keySummary {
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
