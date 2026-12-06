package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// Claude keeps every promise of the Runtime port, as the recorded fake in
// the contract package does: its version through the runner it is handed,
// command lines it builds without running them, a stand-down it never
// types, and its record that can't be read kept as unread while its list
// is down. It has no way to type, so it has no Typed.
//
// What it costs when this fails: the one real runtime breaks a promise
// the port makes for every runtime, and a second runtime is held to a
// suite the first one doesn't meet.
func TestClaudeKeepsTheRuntimePort(t *testing.T) {
	contract.Runtime(t, func(t *testing.T) contract.RuntimeCase {
		home := t.TempDir()
		records := filepath.Join(home, "sessions")
		if err := os.MkdirAll(records, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"7.json": `{"pid":7,"cwd":"/x","status":"idle"}`, "8.json": `{"pid":`} {
			if err := os.WriteFile(filepath.Join(records, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var ran []string
		c := &Claude{Homes: []Home{{Label: "default", Dir: home, Default: true}}, Run: func(_ context.Context, call Call) ([]byte, error) {
			ran = append(ran, call.String())
			if call.String() == "claude --version" {
				return []byte("2.1.304 (Claude Code)\n"), nil
			}
			return nil, errors.New("the list is down")
		}}
		return contract.RuntimeCase{Runtime: c, Ran: func() []string { return ran }, Session: spec.SessionRef{Runtime: "claude", ID: sid}}
	})
}

// Claude owns the five keys of its block through spec.KeyOwner (block.go's
// OwnedKeys) and keeps the port's promises, as the fake does in kernel/spec:
// each key typed, its words where it has some, a block of them taken whole,
// and a key it does not own, a value of another type or a word outside its
// own refused by name.
//
// What it costs when this fails: a key of Claude's block goes unchecked, or
// a misspelt permission mode passes the check and Claude starts in its own
// default.
func TestTheKeyOwnerContract(t *testing.T) {
	t.Parallel()
	contract.KeyOwner(t, &Claude{}, BlockPermissionMode, BlockCrossSessionInbound, BlockRemoteControl, BlockChrome, BlockPlugins)
}
