package spec_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
)

// The capability set names the design's sixteen and process, then
// output-rewrite (G-529), once each, in the words the design and the docs
// use (#768).
//
// What it costs when this fails: a runtime declares a capability skein does
// not check, or skein checks one no runtime can declare, and a feature is
// on or off for the wrong reason.
func TestTheCapabilitiesAreDesign006sAndProcess(t *testing.T) {
	want := []spec.Capability{"status", "session-id", "resume", "brief", "brief-after-compact", "guard-dynamic",
		"guard-closed", "ask-block", "wake-idle", "stop-block", "waiting", "messaging", "context-control",
		"strict-mcp", "account", "attach", "process", "output-rewrite"}
	if !slices.Equal(spec.Capabilities, want) {
		t.Errorf("the capabilities are %v, want %v", spec.Capabilities, want)
	}
	s := spec.CapabilitySet{spec.CapResume: true}
	if !s.Has(spec.CapResume) || s.Has(spec.CapProcess) {
		t.Errorf("%v: Has is wrong", s)
	}
}

// A session skein starts carries its project and agent, and what is set of
// the rest, in its environment; its session id is a UUID version 4.
func TestAStartsEnvironmentAndSessionID(t *testing.T) {
	env := spec.Env(spec.StartSpec{Project: "acme", Agent: "builder-2", Kind: "builder", ConfigDir: "/home/someone"})
	if env["SKEIN_PROJECT"] != "acme" || env["SKEIN_AGENT"] != "builder-2" || env["SKEIN_KIND"] != "builder" || env["CLAUDE_CONFIG_DIR"] != "/home/someone" {
		t.Errorf("env %v", env)
	}
	if _, ok := env["SKEIN_START_ID"]; ok {
		t.Errorf("an unset start id is in the environment: %v", env)
	}
	// the inbox line a first prompt carried notes to, only with the notes (#398)
	if env := spec.Env(spec.StartSpec{Project: "acme", Agent: "builder-2", Wake: "skein (hub, 09:00Z): take #12", WakeMark: 4}); env[spec.EnvCarried] != "4" {
		t.Errorf("a start with a wake: env %v", env)
	}
	if env := spec.Env(spec.StartSpec{Project: "acme", Agent: "builder-2", WakeMark: 4}); env[spec.EnvCarried] != "" {
		t.Errorf("a start without a wake passed a mark: env %v", env)
	}
	id, err := spec.NewSessionID()
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(id) {
		t.Errorf("session id %q, %v", id, err)
	}
}

// The KeyOwner contract (P12), on the fake: the suite is
// kernel/spec/contract's KeyOwner, which each runtime that owns its keys runs
// in its own package, Claude's in adapters/runtime/claude.
//
// What it costs when this fails: a runtime's block takes a key nobody reads,
// a misspelt permission word passes the check and the runtime starts in its
// own default, or the core has to parse a vendor's keys to find out.
func TestTheKeyOwnerContract(t *testing.T) {
	contract.KeyOwner(t, fake.Runtime{}, "approval_mode", "sandbox", "extra_dirs")
}
