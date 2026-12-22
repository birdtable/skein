package spec

import (
	"errors"
	"fmt"
	"time"
)

// The hook's question to skein-engine and the engine's answer, as JSON on
// its socket, from the command line's hook to the engine's local service
// and back: the one definition the client and the engine both build
// against. Each carries Contract, as the socket's other messages do.

// HookAskPath is the path of the call.
const HookAskPath = "/hook"

// HookAsk is one hook event, put to the engine by the hook the runtime ran.
type HookAsk struct {
	Contract int `json:"contract"`
	// ID names the question. Every line written in answering it takes its id
	// from this one, by the engine or by the hook when no answer came, so a
	// record that keeps one row an id keeps the event once.
	ID string `json:"id,omitempty"`
	// Runtime and Event are the words of the hook line, and Guard the
	// guard's word on it, "" for an entry that only records.
	Runtime string `json:"runtime"`
	Event   string `json:"event"`
	Guard   string `json:"guard,omitempty"`
	// Caller is what the session's environment says of itself.
	Caller HookCaller `json:"caller"`
	// Payload is the runtime's own bytes, whole and unread by the hook.
	Payload []byte `json:"payload,omitempty"`
	// Started is when the hook started.
	Started time.Time `json:"started"`
	// By is when the hook gives the question up, on this machine's clock,
	// and zero where it never does. An answer ready too near it may reach no
	// one, so no record says it allowed.
	By time.Time `json:"by,omitzero"`
	// AloneAfter, above 0, asks for the answer a plain entry gives alone,
	// the Engine's having been waited for that long: from local files, no
	// row read or written. The Engine's own, never sent: a hook program
	// answers alone itself.
	AloneAfter time.Duration `json:"-"`
}

// HookCaller is what the launch put in the session's environment, each ""
// or 0 where it said nothing. All of it is claimed: the engine decides who
// is calling.
type HookCaller struct {
	Project    string `json:"project,omitempty"`
	Agent      string `json:"agent,omitempty"`
	Run        string `json:"run,omitempty"`
	StartID    string `json:"start_id,omitempty"`
	InstanceOf string `json:"instance_of,omitempty"`
	// Config is the hash of the config the start resolved.
	Config string `json:"config,omitempty"`
	// LaunchContract is the contract of the skein that launched the
	// session, as the environment spells it, held to ContractVersion; it is
	// not HookAsk.Contract, the door's number, which moves on its own.
	LaunchContract string `json:"launch_contract,omitempty"`
	// Home, Account and AccountBy are the account the session runs on.
	Home      string `json:"home,omitempty"`
	Account   string `json:"account,omitempty"`
	AccountBy string `json:"account_by,omitempty"`
	// PID is the runtime's process.
	PID int `json:"pid,omitempty"`
	// Carried is the inbox line the start's first prompt carried notes to.
	Carried int `json:"carried,omitempty"`
	// Marker is the session's random marker, "" for a launch that gave none.
	Marker string `json:"marker,omitempty"`
}

// A HookDecision is what the engine decided of a HookAsk.
type HookDecision string

// The three decisions: the event goes ahead, it is refused, or the runtime
// asks the person.
const (
	HookAllow  HookDecision = "allow"
	HookRefuse HookDecision = "refuse"
	HookPrompt HookDecision = "ask"
)

// HookAnswer is the engine's answer to a HookAsk.
type HookAnswer struct {
	Contract int          `json:"contract"`
	Decision HookDecision `json:"decision"`
	// Reason is why, in words, for a refusal and a prompt.
	Reason string `json:"reason,omitempty"`
	// Stdout, Stderr and Exit are the answer in the runtime's own form,
	// which the hook writes out as they are.
	Stdout []byte `json:"stdout,omitempty"`
	Stderr []byte `json:"stderr,omitempty"`
	Exit   int    `json:"exit,omitempty"`
}

// ErrHookAnswer is what a HookAnswer that is not well formed fails with.
var ErrHookAnswer = errors.New("not an answer to a hook")

// Check is whether a is well formed: one of the three decisions, with a
// reason wherever it does not allow.
func (a HookAnswer) Check() error {
	switch {
	case a.Decision != HookAllow && a.Decision != HookRefuse && a.Decision != HookPrompt:
		return fmt.Errorf("%w: decision %q is not allow, refuse or ask", ErrHookAnswer, a.Decision)
	case a.Decision != HookAllow && a.Reason == "":
		return fmt.Errorf("%w: %s carries no reason", ErrHookAnswer, a.Decision)
	}
	return nil
}
