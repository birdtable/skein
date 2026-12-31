//go:build cgo

package main

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An event kept unsent with a megabyte of data, such as a long pasted prompt,
// is taken in whole, and so is the one after it.
//
// What it costs when this fails: one long prompt keeps every later event of
// its fleet out of the database, for as long as its file is there.
func TestAnEventOfAMegabyteIsTakenInAndHoldsBackNoOther(t *testing.T) {
	t.Parallel()
	b, home := builtForRounds(t)
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte(noAgents(home)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	p, err := b.Env("SKEIN_GH=/nonexistent/gh", "SKEIN_CSWAP_DIR="+filepath.Join(home, "no-switcher")).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	state := stateIn(t, home)
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	at := time.Now().UTC()
	for i, prompt := range []string{strings.Repeat("a long prompt ", 80<<10), "a short one"} {
		e := unsent.Filled(spec.SpoolEvent{TS: at.Add(time.Duration(i) * time.Second), Project: "acme", Agent: "builder-1",
			Session: "11111111-1111-4111-8111-000000000000", Kind: "turn.start", Src: spec.SrcHook, Data: map[string]any{"prompt": prompt}})
		if _, err := unsent.Hold(state, e); err != nil {
			t.Fatal(err)
		}
	}
	for {
		n, _, err := unsent.Waiting(state)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%d of 2 events still wait", n)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if left, err := unsent.Sessions(state, "acme"); err != nil || len(left) != 0 {
		t.Errorf("refused events of %v, %v, want both taken in", left, err)
	}
}
