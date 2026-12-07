package hooks

import (
	"strconv"
	"testing"

	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// EnvFrom reads each variable of a launch into its Env field, the SKEIN_
// names unchanged.
func TestEnvFromReadsTheLaunchsVariables(t *testing.T) {
	vars := map[string]string{
		"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2", "SKEIN_START_ID": "01J", "SKEIN_INSTANCE_OF": "builder",
		"SKEIN_CONFIG": "3f2a", "SKEIN_HOME": "/h", "SKEIN_ACCOUNT": "work", "SKEIN_ACCOUNT_BY": "cswap",
		"SKEIN_CONTRACT": "1", "SKEIN_RUN": "r1", "CLAUDE_PID": "42", "SKEIN_INBOX_CARRIED": "3",
	}
	e := EnvFrom(func(k string) string { return vars[k] })
	if e.Project != "acme" || e.Agent != "builder-2" || e.StartID != "01J" || e.InstanceOf != "builder" || e.Config != "3f2a" ||
		e.Home != "/h" || e.Account != "work" || e.AccountBy != "cswap" || e.Contract != "1" || e.Run != "r1" || e.PID != 42 || e.Carried != 3 {
		t.Errorf("%+v", e)
	}
	if !e.Skein() || (Env{Project: "acme"}).Skein() {
		t.Error("a session is skein's only with a project and an agent (R2)")
	}
	if got := EnvFrom(func(string) string { return "" }); got != (Env{}) {
		t.Errorf("an empty launch: %+v", got)
	}
}

// A hook of another contract version than its launch says a mismatch; the
// same version, or a launch that did not say, none.
func TestEnvMismatch(t *testing.T) {
	here := strconv.Itoa(brief.Contract)
	if l := (Env{Contract: here}).Mismatch(); l != "" {
		t.Errorf("same version: %q", l)
	}
	if l := (Env{}).Mismatch(); l != "" {
		t.Errorf("no contract: %q", l)
	}
	if l := (Env{Contract: here + "9"}).Mismatch(); l != "skein: "+reasons.ContractMismatch(here+"9", here) {
		t.Errorf("another version: %q", l)
	}
}
