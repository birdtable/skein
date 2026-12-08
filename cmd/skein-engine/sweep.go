package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/registry"
)

// sweepRule is a fleet's rule for its database's detail, read as the Engine
// asks: its skein.toml's [record] keep_days, else machine.toml's [store]
// keep_days, else retain's default; machine.toml's sweep_every and
// note_keep_days. Each names the file's version that set it.
func sweepRule(d paths.Dirs) func(fleet string) (spec.SweepRule, error) {
	return func(fleet string) (spec.SweepRule, error) {
		rule := spec.SweepRule{KeepDays: retain.DefaultKeepDays, From: "the default", Every: retain.DefaultSweepEvery,
			NoteKeepDays: retain.DefaultNoteKeepDays}
		path, err := machine.ConfigPath(d)
		if err != nil {
			return rule, err
		}
		c, err := machine.ReadConfig(path)
		switch {
		case errors.Is(err, machine.ErrNoConfig):
		case err != nil:
			return rule, err
		default:
			rule.Every, rule.NoteKeepDays = c.SweepEvery(), c.NoteKeepDays()
			if c.Store.KeepDays != nil {
				rule.KeepDays, rule.From = c.KeepDays(), "machine.toml [store] keep_days"
				if rule.Config, err = version(path); err != nil {
					return rule, err
				}
			}
		}
		e, ok, err := registry.Lookup(d, fleet)
		if err != nil || !ok {
			return rule, err
		}
		b, err := os.ReadFile(e.File)
		if err != nil {
			return rule, err
		}
		f, err := formation.Parse(e.File, b)
		if err != nil {
			return rule, fmt.Errorf("%s's skein.toml: %w", fleet, err)
		}
		if n, set := f.KeepDays(); set {
			rule.KeepDays, rule.From, rule.Config = n, "skein.toml [record] keep_days", digest(b)
		}
		return rule, nil
	}
}

// version is the digest of the file at path as it is now.
func version(path string) (string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // machine.toml, skein's own config
	if err != nil {
		return "", err
	}
	return digest(b), nil
}

// digest is b's sha256, its first 12 hex digits: a config's version.
func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}
