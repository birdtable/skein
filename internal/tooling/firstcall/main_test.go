package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A fleet written in part and then grown is the fleet written whole, byte
// for byte: what an index made over the part read is the head of what it
// reads on, as a live transcript's is.
//
// What it costs when this fails: scripts/firstcall times a view over files
// that changed under its index, which no live view sees.
func TestAFleetGrownIsTheFleetWrittenWhole(t *testing.T) {
	const now = "2026-10-21T12:00:00Z"
	// one folder for both, since the folder is in every line's cwd
	d := t.TempDir()
	grown, whole := filepath.Join(d, "fleet"), filepath.Join(d, "whole")
	if _, err := write(grown, 1, 1, 0.002, 400, now); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(grown, whole); err != nil {
		t.Fatal(err)
	}
	for _, part := range []float64{0.1, 1} {
		if _, err := write(grown, part, 1, 0.002, 400, now); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	err := filepath.WalkDir(filepath.Join(whole, "claude"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(whole, p)
		a, err := os.ReadFile(filepath.Join(grown, rel)) //nolint:gosec // the test's own files
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // the test's own files
		if err != nil {
			return err
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s: grown %d bytes, whole %d", rel, len(a), len(b))
		}
		n++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 129 {
		t.Errorf("%d files, want 129", n)
	}
}
