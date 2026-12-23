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

	key = domainroster.Key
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
	keyEffort         = domainroster.KeyEffort
	keyMode           = domainroster.KeyMode
	keyAllow          = domainroster.KeyAllow
	keyIdle           = domainroster.KeyIdle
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
	keyKind           = domainroster.KeyKind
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

// Nearest is the known name closest to got, "" when none is close, as
// every "Did you mean" of skein's says it.
func Nearest(got string, known []string) string { return nearest.Name(got, known) }

func suggest(got string, known []string) string { return nearest.Name(got, known) }
