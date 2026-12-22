package hooktoken

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A token names its session and no other: read back under its key it is the
// caller it was minted for, without a process; changed by one byte, signed
// under another key, cut short or with its caller swapped for another's it
// is refused; and one that names no session is never minted.
//
// What it costs when this fails: an agent speaks to the Engine as another
// agent, and a refusal is recorded against, or lifted for, the wrong one.
func TestATokenIsItsSessionsAlone(t *testing.T) {
	t.Parallel()
	key, other := bytes.Repeat([]byte{1}, keySize), bytes.Repeat([]byte{2}, keySize)
	mint := func(agent string) string {
		tok, err := Mint(key, spec.HookCaller{Project: "acme", Agent: agent, StartID: "01J", PID: 7})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	mine, hubs := mint("builder-2"), mint("hub")
	if c, err := Caller(key, mine); err != nil || c != (spec.HookCaller{Project: "acme", Agent: "builder-2", StartID: "01J"}) {
		t.Fatalf("the token reads as %+v, %v", c, err)
	}
	said, sum, _ := strings.Cut(mine, ".")
	hubSaid, _, _ := strings.Cut(hubs, ".")
	for name, tok := range map[string]string{
		"none": "", "the prefix alone": Prefix, "no signature": said, "an empty signature": said + ".",
		"another's name under its signature": hubSaid + "." + sum, "no prefix": strings.TrimPrefix(mine, Prefix), "cut short": mine[:len(mine)-4],
	} {
		if _, err := Caller(key, tok); !errors.Is(err, ErrToken) {
			t.Errorf("%s: %v, want ErrToken", name, err)
		}
	}
	for name, k := range map[string][]byte{"another key": other, "no key": nil} {
		if _, err := Caller(k, mine); !errors.Is(err, ErrToken) {
			t.Errorf("under %s: %v, want ErrToken", name, err)
		}
	}
	if _, err := Mint(key, spec.HookCaller{Project: "acme", Agent: "hub"}); !errors.Is(err, ErrToken) {
		t.Errorf("a token with no start was minted: %v", err)
	}
}

// The key is made once and read back the same, and is not there before.
//
// What it costs when this fails: each restart of the Engine refuses every
// tool call of every session started before it.
func TestTheKeyIsMadeOnce(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	if _, err := ReadKey(state); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a key nobody made: %v, want not there", err)
	}
	made, err := Key(state)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Key(state); err != nil || !bytes.Equal(again, made) {
		t.Errorf("the key changed when asked for again: %v", err)
	}
}

// Many that make the key at once are all given the one that is kept, and
// leave no other file.
//
// What it costs when this fails: a session started as the Engine starts
// holds a token under a key that was written over, and each of its tool
// calls is refused.
func TestTheKeyIsOneHoweverManyMakeIt(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	const makers = 16
	keys, start := make([][]byte, makers), make(chan struct{})
	var wg sync.WaitGroup
	for i := range makers {
		wg.Go(func() {
			<-start
			k, err := Key(state)
			if err != nil {
				t.Error(err)
			}
			keys[i] = k
		})
	}
	close(start)
	wg.Wait()
	kept, err := ReadKey(state)
	if err != nil {
		t.Fatal(err)
	}
	for i, k := range keys {
		if !bytes.Equal(k, kept) {
			t.Errorf("maker %d was given another key than the one kept", i)
		}
	}
	files, err := os.ReadDir(filepath.Join(state, spec.EngineSocketFolder))
	if err != nil || len(files) != 1 {
		t.Errorf("%d files left beside the key, %v; want the key alone", len(files)-1, err)
	}
}

// Redaction takes a whole token out of a printed environment, whatever its
// caller holds.
//
// What it costs when this fails: a session that prints its environment
// leaves its token in the record, and in every export of it.
func TestRedactionTakesATokenOut(t *testing.T) {
	t.Parallel()
	tok, err := Mint(bytes.Repeat([]byte{1}, keySize), spec.HookCaller{Project: "acme", Agent: "hub", StartID: "01J", Account: "a?>~"})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"X=" + tok + " Y=1", `{"v":"` + tok + `"}`, "Bearer " + tok} {
		hits := redact.Scan(line)
		found := false
		for _, h := range hits {
			found = found || h.Rule == "skein-hook-token"
		}
		if !found {
			t.Errorf("no rule takes the token out of %q", strings.Replace(line, tok, "<token>", 1))
		}
	}
}
