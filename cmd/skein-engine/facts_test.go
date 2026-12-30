//go:build cgo

package main

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// A fleet's facts, through the client and a real engine, keep the contract
// its database keeps: the door reaches the fleet's own writer, and a note
// put twice is written once.
//
// What it costs when this fails: the view's feeders write to an engine
// that drops what they read, and every transcript is read from its start.
func TestTheEngineKeepsAFleetsFacts(t *testing.T) {
	t.Parallel()
	kepttest.FactRows(t, func(t *testing.T) spec.FactRows {
		t.Helper()
		addr, getenv, stop := engineUp(t)
		// stopped and waited for before the case's folder goes: a cleanup
		// runs before the ones registered ahead of it, ShortDir's removal
		t.Cleanup(func() { stop() })
		if code := ownAcme(t, addr, filepath.Join(getenv(appdirs.HomeVar), "skein.toml")); code != http.StatusOK {
			t.Fatalf("own acme: %d", code)
		}
		return engineclient.New(addr, engineclient.Dial{})
	})
}
