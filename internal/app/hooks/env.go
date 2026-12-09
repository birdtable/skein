package hooks

import (
	"strconv"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EnvContract is the variable a launch carries skein's contract version in.
const EnvContract = "SKEIN_CONTRACT"

// Mismatch is the line a hook of another contract version than its launch
// says, "" when they agree or the launch did not say (nothing to compare).
func (e Env) Mismatch() string {
	want := strconv.Itoa(spec.ContractVersion)
	if e.Contract == "" || e.Contract == want {
		return ""
	}
	return "skein: " + reasons.ContractMismatch(e.Contract, want)
}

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
}

// EnvRun is the variable a launch passes its run id in.
const EnvRun = "SKEIN_RUN"

// Skein is whether the session is one skein started: a session without
// SKEIN_PROJECT and SKEIN_AGENT is left alone.
func (e Env) Skein() bool { return e.Project != "" && e.Agent != "" }

// EnvFrom reads Env through get, os.Getenv in the binary.
func EnvFrom(get func(string) string) Env {
	pid, _ := strconv.Atoi(get("CLAUDE_PID"))
	carried, _ := strconv.Atoi(get(spec.EnvCarried))
	return Env{Carried: max(carried, 0), Project: get("SKEIN_PROJECT"), Agent: get("SKEIN_AGENT"), StartID: get("SKEIN_START_ID"), Roster: get("SKEIN_ROSTER"),
		InstanceOf: get("SKEIN_INSTANCE_OF"), Config: get(config.EnvVar), Home: get("SKEIN_HOME"), Account: get("SKEIN_ACCOUNT"), AccountBy: get("SKEIN_ACCOUNT_BY"), Contract: get(EnvContract), Run: get(EnvRun), PID: max(pid, 0)}
}
