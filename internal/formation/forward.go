// Package formation is a project's skein.toml read from its file: the
// roster's types, constants and checks live in domain/roster, and this
// package reads the file into them (load.go), decodes its TOML (decode.go),
// edits it in place (edit.go), and forwards every name the roster took from
// it, so its importers read on unchanged.
package formation

import (
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster" // a test of this package names a const roster
)

// The roster's types, as formation named them.
type (
	// Agent is the roster's Agent.
	Agent = domainroster.Agent
	// AnchorSetting is the roster's AnchorSetting.
	AnchorSetting = domainroster.AnchorSetting
	// Anchoring is the roster's Anchoring.
	Anchoring = domainroster.Anchoring
	// Brief is the roster's Brief.
	Brief = domainroster.Brief
	// Entry is the roster's Entry.
	Entry = domainroster.Entry
	// Formation is the roster's Formation.
	Formation = domainroster.Formation
	// Gate is the roster's Gate.
	Gate = domainroster.Gate
	// Irreversible is the roster's Irreversible.
	Irreversible = domainroster.Irreversible
	// Kind is the roster's Kind.
	Kind = domainroster.Kind
	// Notify is the roster's Notify.
	Notify = domainroster.Notify
	// NotifyChannel is the roster's NotifyChannel.
	NotifyChannel = domainroster.NotifyChannel
	// NotifyRoute is the roster's NotifyRoute.
	NotifyRoute = domainroster.NotifyRoute
	// Phase is the roster's Phase.
	Phase = domainroster.Phase
	// PhaseRules is the roster's PhaseRules.
	PhaseRules = domainroster.PhaseRules
	// Record is the roster's Record.
	Record = domainroster.Record
	// RepoSettings is the roster's RepoSettings.
	RepoSettings = domainroster.RepoSettings
	// Report is the roster's Report.
	Report = domainroster.Report
	// Rules is the roster's Rules.
	Rules = domainroster.Rules
	// RunLog is the roster's RunLog.
	RunLog = domainroster.RunLog
	// RunLogTable is the roster's RunLogTable.
	RunLogTable = domainroster.RunLogTable
	// Runs is the roster's Runs.
	Runs = domainroster.Runs
	// Send is the roster's Send.
	Send = domainroster.Send
	// Setup is the roster's Setup.
	Setup = domainroster.Setup
	// StateRules is the roster's StateRules.
	StateRules = domainroster.StateRules
	// Superset is the roster's Superset.
	Superset = domainroster.Superset
	// Sweep is the roster's Sweep.
	Sweep = domainroster.Sweep
	// Talk is the roster's Talk.
	Talk = domainroster.Talk
	// Team is the roster's Team.
	Team = domainroster.Team
)

// The roster's constants, as formation named them.
const (
	AgentsDir              = domainroster.AgentsDir
	AnchorFolder           = domainroster.AnchorFolder
	AnchorService          = domainroster.AnchorService
	AskBlock               = domainroster.AskBlock
	AskRecord              = domainroster.AskRecord
	ChannelInbox           = domainroster.ChannelInbox
	ChannelPush            = domainroster.ChannelPush
	Claude                 = domainroster.Claude
	DefaultAnchorEvery     = domainroster.DefaultAnchorEvery
	DefaultCharsPerToken   = domainroster.DefaultCharsPerToken
	DefaultFailedTurnsFlag = domainroster.DefaultFailedTurnsFlag
	DefaultFeedFor         = domainroster.DefaultFeedFor
	DefaultHeldNoteTTL     = domainroster.DefaultHeldNoteTTL
	DefaultMaxAge          = domainroster.DefaultMaxAge
	DefaultNightMin        = domainroster.DefaultNightMin
	DefaultNoteHeldAfter   = domainroster.DefaultNoteHeldAfter
	DefaultPushRetries     = domainroster.DefaultPushRetries
	DefaultRestartAfter    = domainroster.DefaultRestartAfter
	DefaultRestartGap      = domainroster.DefaultRestartGap
	DefaultRestartMax      = domainroster.DefaultRestartMax
	DefaultRestartWindow   = domainroster.DefaultRestartWindow
	DefaultRestartsFlag    = domainroster.DefaultRestartsFlag
	DefaultRunsDir         = domainroster.DefaultRunsDir
	DefaultRunsWarnPerHour = domainroster.DefaultRunsWarnPerHour
	DefaultSendWait        = domainroster.DefaultSendWait
	DefaultStandDownUnread = domainroster.DefaultStandDownUnread
	DefaultSweepEvery      = domainroster.DefaultSweepEvery
	DefaultSweepRestart    = domainroster.DefaultSweepRestart
	DefaultTalkWindow      = domainroster.DefaultTalkWindow
	DefaultTrustFolders    = domainroster.DefaultTrustFolders
	DefaultWakeWithin      = domainroster.DefaultWakeWithin
	FileName               = domainroster.FileName
	KindsDir               = domainroster.KindsDir
	LandVerdict            = domainroster.LandVerdict
	LeastSweepEvery        = domainroster.LeastSweepEvery
	MaxCharsPerToken       = domainroster.MaxCharsPerToken
	MaxContext             = domainroster.MaxContext
	MaxPushRetries         = domainroster.MaxPushRetries
	MaxSendWait            = domainroster.MaxSendWait
	MaxSummary             = domainroster.MaxSummary
	MaxTalkWindow          = domainroster.MaxTalkWindow
	MaxTeam                = domainroster.MaxTeam
	MaxWakeWithin          = domainroster.MaxWakeWithin
	MinBriefChars          = domainroster.MinBriefChars
	MinContext             = domainroster.MinContext
	MostSweepEvery         = domainroster.MostSweepEvery
	Never                  = domainroster.Never
	NoticeApproval         = domainroster.NoticeApproval
	NoticeAsk              = domainroster.NoticeAsk
	NoticeInfo             = domainroster.NoticeInfo
	Operator               = domainroster.Operator
	OperatorNone           = domainroster.OperatorNone
	RunLogTry              = domainroster.RunLogTry
	SSH                    = domainroster.SSH
	SetupOnChange          = domainroster.SetupOnChange
	SetupOnCreate          = domainroster.SetupOnCreate
	ToLead                 = domainroster.ToLead
	ToOperator             = domainroster.ToOperator
)

// Allows is domainroster.Allows.
func Allows(list []string, v string) bool { return domainroster.Allows(list, v) }

// AskModeOf is domainroster.AskModeOf.
func AskModeOf(state, own string) string { return domainroster.AskModeOf(state, own) }

// AskModes is domainroster.AskModes.
func AskModes() []string { return domainroster.AskModes() }

// DefaultUrgent is domainroster.DefaultUrgent.
func DefaultUrgent() []string { return domainroster.DefaultUrgent() }

// GatePattern is domainroster.GatePattern.
func GatePattern(rule string) (string, bool) { return domainroster.GatePattern(rule) }

// IsName is domainroster.IsName.
func IsName(s string) bool { return domainroster.IsName(s) }

// IsRepo is domainroster.IsRepo.
func IsRepo(repo string) bool { return domainroster.IsRepo(repo) }

// Launchers is domainroster.Launchers.
func Launchers() []string { return domainroster.Launchers() }

// LineOf is domainroster.LineOf.
func LineOf(lines map[string]int, path string) int { return domainroster.LineOf(lines, path) }

// MatchPath is domainroster.MatchPath.
func MatchPath(pattern, p string) bool { return domainroster.MatchPath(pattern, p) }

// Named is domainroster.Named.
func Named(path string) string { return domainroster.Named(path) }

// NoticeKinds is domainroster.NoticeKinds.
func NoticeKinds() []string { return domainroster.NoticeKinds() }

// NotifyChannels is domainroster.NotifyChannels.
func NotifyChannels() []string { return domainroster.NotifyChannels() }

// ParseDuration is domainroster.ParseDuration.
func ParseDuration(s string) (time.Duration, bool) { return domainroster.ParseDuration(s) }

// ParseQuiet is domainroster.ParseQuiet.
func ParseQuiet(s string) (from, to time.Duration, ok bool) { return domainroster.ParseQuiet(s) }

// SSHIsTheMachines is domainroster.SSHIsTheMachines.
func SSHIsTheMachines() string { return domainroster.SSHIsTheMachines() }

// Starter is domainroster.Starter.
func Starter(project, version, repo string) []byte {
	return domainroster.Starter(project, version, repo)
}

// TeamStarter is domainroster.TeamStarter.
func TeamStarter(project, version, repo string, n int) []byte {
	return domainroster.TeamStarter(project, version, repo, n)
}

// The runtimes and the starts the roster knows, as formation named them:
// the roster's own slices, never a copy.
var (
	Runtimes = domainroster.Runtimes //nolint:gochecknoglobals // a forward of roster's list
	Starts   = domainroster.Starts   //nolint:gochecknoglobals // a forward of roster's list
)
