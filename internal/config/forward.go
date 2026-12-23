// Package config holds an agent's settings in four
// files, one per context, resolved into one effective config, with the file
// and line each value came from.
//
//	machine.toml  [defaults]   this machine's limits and denies (XDG config dir)
//	skein.toml    [defaults]   the project's: every agent in it
//	kinds/<kind>.toml          one kind of agent
//	agents/<name>.toml         one agent's exceptions
//
// Beside each sits an optional Markdown file of instructions: machine.md,
// skein.md, kinds/<kind>.md, agents/<name>.md. It reads and changes nothing.
package config

// The key table lives in domain/roster (keys.go); these are the names this
// package and its importers read it by, each going as its file moves there.

import (
	domainroster "github.com/birdtable/skein/internal/domain/roster" // a test of this package names a const roster
	"github.com/birdtable/skein/internal/kernel/nearest"
)

type (
	// Level is the roster's Level.
	Level = domainroster.Level
	// Class is the roster's Class.
	Class = domainroster.Class

	// Effective is the roster's Effective.
	Effective = domainroster.Effective
	// Instruction is the roster's InstructionFile.
	Instruction = domainroster.InstructionFile
	// Limits is the roster's Limits.
	Limits = domainroster.Limits
	// Source is the roster's Source.
	Source = domainroster.Source
	// DenyRule is the roster's DenyRule.
	DenyRule = domainroster.DenyRule
	// Change is the roster's Change.
	Change = domainroster.Change
	// Field is the roster's Field.
	Field = domainroster.Field

	key = domainroster.Key
)

// Schema is domainroster.EffectiveSchema.
const Schema = domainroster.EffectiveSchema

// What a change takes, as config named it.
const (
	NextCompaction = domainroster.NextCompaction
	RestartResume  = domainroster.RestartResume
	RestartFresh   = domainroster.RestartFresh
	RestartAccount = domainroster.RestartAccount
	NextPlan       = domainroster.NextPlan
	NextRound      = domainroster.NextRound
	NextStart      = domainroster.NextStart
)

// The levels, as config named them.
const (
	Builtin = domainroster.LevelBuiltin
	Machine = domainroster.LevelMachine
	Project = domainroster.LevelProject
	Kind    = domainroster.LevelKind
	Agent   = domainroster.LevelAgent
)

// The classes, as config named them.
const (
	Scalar     = domainroster.Override
	Ceiling    = domainroster.Strictest
	Grant      = domainroster.Grant
	Deny       = domainroster.Deny
	Accumulate = domainroster.Accumulate
)

// The table's constants, as config named them.
const (
	MaxLine               = domainroster.MaxLine
	AccountDialogFresh    = domainroster.AccountDialogFresh
	AccountDialogResume   = domainroster.AccountDialogResume
	AccountDialogReport   = domainroster.AccountDialogReport
	DefaultAccountDialog  = domainroster.DefaultAccountDialog
	DefaultMessageWindow  = domainroster.DefaultMessageWindow
	DefaultMessageMax     = domainroster.DefaultMessageMax
	DefaultMessageCeiling = domainroster.DefaultMessageCeiling
	DefaultContextWarn    = domainroster.DefaultContextWarn
	DefaultContextWindow  = domainroster.DefaultContextWindow
)

const (
	keyModel          = domainroster.KeyModel
	keyMode           = domainroster.KeyMode
	keyParkAfter      = domainroster.KeyParkAfter
	keyIdleNotice     = domainroster.KeyIdleNotice
	keyResumeMax      = domainroster.KeyResumeMax
	keyContext        = domainroster.KeyContext
	keyContextMax     = domainroster.KeyContextMax
	keyContextWarn    = domainroster.KeyContextWarn
	keyContextWindow  = domainroster.KeyContextWindow
	keyMCP            = domainroster.KeyMCP
	keyRemote         = domainroster.KeyRemote
	keyStartPrompt    = domainroster.KeyStartPrompt
	keyMax            = domainroster.KeyMax
	keyWorktree       = domainroster.KeyWorktree
	keySummary        = domainroster.KeySummary
	keyRuntime        = domainroster.KeyRuntime
	keyInbound        = domainroster.KeyInbound
	keyMessageMax     = domainroster.KeyMessageMax
	keyMessageWindow  = domainroster.KeyMessageWindow
	keyMessageCeiling = domainroster.KeyMessageCeiling
	keyLauncher       = domainroster.KeyLauncher
	keyStart          = domainroster.KeyStart
	keyAskMode        = domainroster.KeyAskMode
	keyAccount        = domainroster.KeyAccount
	keyAccountResume  = domainroster.KeyAccountResume
	keyAccountDialog  = domainroster.KeyAccountDialog
	keyChrome         = domainroster.KeyChrome
	keyPlugins        = domainroster.KeyPlugins
	keyPluginsEnabled = domainroster.KeyPluginsEnabled
	keySkillsEnabled  = domainroster.KeySkillsEnabled
	keyClaudeAISkills = domainroster.KeyClaudeAISkills
	keyMCPStrict      = domainroster.KeyMCPStrict
	keyEnv            = domainroster.KeyEnv
	keyBudget         = domainroster.KeyBudget
)

func keyNamed(name string) (key, bool) { return domainroster.KeyNamed(name) }

// CheckSetting is domainroster.CheckSetting.
func CheckSetting(name string, value any) string { return domainroster.CheckSetting(name, value) }

// Diff is domainroster.Diff.
func Diff(old, now Effective) []Change { return domainroster.Diff(old, now) }

// Fields is domainroster.Fields.
func Fields(e Effective) []Field { return domainroster.Fields(e) }

// Unset is domainroster.Unset.
func Unset(e Effective) []string { return domainroster.Unset(e) }

// Thousands is domainroster.Thousands.
func Thousands(n int) string { return domainroster.Thousands(n) }

// Nearest is the known name closest to got, "" when none is close, as
// every "Did you mean" of skein's says it.
func Nearest(got string, known []string) string { return nearest.Name(got, known) }

func suggest(got string, known []string) string { return nearest.Name(got, known) }
