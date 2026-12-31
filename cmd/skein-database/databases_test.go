//go:build cgo

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fleet's damaged file is named with its reason, and the machine's
// database beside it opens.
//
// What it costs when this fails: one damaged file keeps every fleet of the
// machine from its rows.
func TestADamagedFileStopsNoOther(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	file, err := h.dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("not a database\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _ := up(t, h.starter(t))
	if err := c.Open(t.Context(), "fleet-acme"); err == nil {
		t.Error("a damaged file opened")
	}
	if err := c.Open(t.Context(), "machine"); err != nil {
		t.Errorf("the machine's database beside it: %v", err)
	}
	if err := c.Open(t.Context(), "fleet-tidy"); err == nil || !strings.Contains(err.Error(), "no such database") {
		t.Errorf("a fleet with no database: %v", err)
	}
	got, err := c.Health(t.Context())
	if err != nil || len(got.Broken) != 1 || got.Broken[0].Name != "fleet-acme" || got.Broken[0].Reason == "" {
		t.Errorf("its health names %+v broken, %v, want fleet-acme alone, with why", got.Broken, err)
	}
}
