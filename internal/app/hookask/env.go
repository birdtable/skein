package hookask

import (
	"strconv"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The variables a launch carries skein's contract version, its run id and
// the hash of the config the start resolved in. EnvConfig is config's
// EnvVar, named here so the small hook program reads it without the config
// package (env_test.go holds the two equal).
const (
	EnvContract = "SKEIN_CONTRACT"
	EnvRun      = "SKEIN_RUN"
	EnvConfig   = "SKEIN_CONFIG"
)

// Env is who the session is, from the launch's environment, never
// the hook line.
type Env struct {
	Project, Agent, StartID, InstanceOf string
	// Config is SKEIN_CONFIG, the hash of the config the start resolved.
	Config string
	// Roster is SKEIN_ROSTER, the project's skein.toml as the launch read it,
	// "" for a session that was not given it.
	Roster string
	// Home, Account and AccountBy are SKEIN_HOME, SKEIN_ACCOUNT and
	// SKEIN_ACCOUNT_BY: the binding's account, "" where the launch
	// did not say.
	Home, Account, AccountBy string
	// Contract is SKEIN_CONTRACT, the contract version of the skein that
	// launched the session, "" for a launch that did not say.
	Contract string
	// Run is SKEIN_RUN, the run id the launch passed, "" for none.
	Run string
	PID int // $CLAUDE_PID, 0 when unset
	// Carried is SKEIN_INBOX_CARRIED, the inbox line the start's first
	// prompt carried notes to, 0 for none: never delivered again.
	Carried int
	// Asked is EnvAsked, the ask the small hook program handed on, "" for
	// none: no part of who the session is, and never sent to the Engine.
	Asked string
	// Look is whether EnvLook is set: the small hook program waits, and the
	// wait at a stop looks once. Never sent to the Engine either.
	Look bool
}

// Skein is whether the session is one skein started: a session without
// SKEIN_FLEET and SKEIN_AGENT is left alone.
func (e Env) Skein() bool { return e.Project != "" && e.Agent != "" }

// Mismatch is the line a hook of another contract version than its launch
// says, "" when they agree or the launch did not say (nothing to compare).
func (e Env) Mismatch() string {
	want := strconv.Itoa(spec.ContractVersion)
	if e.Contract == "" || e.Contract == want {
		return ""
	}
	return "skein: " + reasons.ContractMismatch(e.Contract, want)
}

// Caller is who asks the Engine, as the door carries it.
func (e Env) Caller() spec.HookCaller {
	return spec.HookCaller{Project: e.Project, Agent: e.Agent, Run: e.Run, StartID: e.StartID, InstanceOf: e.InstanceOf,
		Config: e.Config, LaunchContract: e.Contract, Home: e.Home, Account: e.Account, AccountBy: e.AccountBy,
		PID: e.PID, Carried: e.Carried}
}

// EnvFrom reads Env through get, os.Getenv in the binary.
func EnvFrom(get func(string) string) Env {
	return Env{Carried: number(get(spec.EnvCarried)), Project: get("SKEIN_FLEET"), Agent: get("SKEIN_AGENT"), StartID: get("SKEIN_START_ID"), Roster: get("SKEIN_ROSTER"),
		InstanceOf: get("SKEIN_INSTANCE_OF"), Config: get(EnvConfig), Home: get("SKEIN_HOME"), Account: get("SKEIN_ACCOUNT"), AccountBy: get("SKEIN_ACCOUNT_BY"), Contract: get(EnvContract), Run: get(EnvRun), PID: number(get("CLAUDE_PID")), Asked: get(EnvAsked), Look: get(EnvLook) != ""}
}

// number is s as a count, 0 where it is no number or below 0: an unset or
// torn variable names nothing.
func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return max(n, 0)
}
