package main

// The push hook's weight on this machine (machine.toml's [push]): full, the
// default, runs every branch member; light leaves the members that start a
// compiler or a test to the hosted run, which proves each tree once, and the
// summary names them. SKEIN_PUSH_GATE stands for the setting for one push.

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	kernelspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// pushGateVar is the environment's word for one push, which beats machine.toml.
const pushGateVar = "SKEIN_PUSH_GATE"

// hostedCI is how a light push's skip reason opens, and the summary's
// heading for the members it left out.
const hostedCI = "left to hosted CI"

// A weight is what a branch push runs on this machine. hosted is the ids a
// light push leaves to the hosted run, nil under full; from says which
// setting chose it, and unread why a setting could not be read, in which
// case the push leaves every member marked compiles to the hosted run: a
// machine that can't say it carries the load is not made to.
type weight struct {
	hosted []string
	from   string
	unread string
}

// light is whether the push leaves member id to the hosted run.
func (w weight) light(id string) bool { return slices.Contains(w.hosted, id) }

// readWeight is the branch push's weight for the members ms: SKEIN_PUSH_GATE
// where getenv has it, else machine.toml's [push] in skein's config folder,
// else full. A light setting leaves out push.hosted's ids where it names
// them, else every member marked compiles; one that names an id no member
// marked compiles is unread, since a light push never leaves out a check
// that starts no compiler.
func readWeight(getenv func(string) string, ms []gatefile.Member) weight {
	p, from, err := pushSetting(getenv)
	if err != nil {
		return weight{unread: err.Error()}
	}
	if !p.Light() {
		return weight{from: from}
	}
	compiles := map[string]bool{}
	var all []string
	for _, m := range ms {
		if m.Tier == "pre-push" && m.Compiles && !m.Full {
			compiles[m.ID] = true
			all = append(all, m.ID)
		}
	}
	if len(p.Hosted) == 0 {
		return weight{hosted: all, from: from}
	}
	for _, id := range p.Hosted {
		if !compiles[id] {
			return weight{unread: fmt.Sprintf("machine.toml's push.hosted names %q, and a light push leaves out only %s", id, strings.Join(all, ", "))}
		}
	}
	return weight{hosted: p.Hosted, from: from + " and push.hosted"}
}

// pushSetting is the [push] a branch push reads and where it came from:
// SKEIN_PUSH_GATE's gate with machine.toml's hosted beside it, or
// machine.toml's own, or none.
func pushSetting(getenv func(string) string) (roster.Push, string, error) {
	env, err := roster.ParsePushGate(getenv(pushGateVar))
	if err != nil {
		return roster.Push{}, "", fmt.Errorf("%s: %w", pushGateVar, err)
	}
	p, err := machinePush(getenv)
	switch {
	case env != "" && err == nil:
		if env != roster.PushLight {
			p.Hosted = nil
		}
		p.Gate = env
		return p, pushGateVar + "=" + env, nil
	case env != "":
		return roster.Push{Gate: env}, pushGateVar + "=" + env, nil
	case err != nil:
		return roster.Push{}, "", err
	}
	return p, "machine.toml's push.gate", nil
}

// machinePush is machine.toml's [push], the zero Push where there is no
// machine.toml.
func machinePush(getenv func(string) string) (roster.Push, error) {
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		return roster.Push{}, fmt.Errorf("skein's folders: %w", err)
	}
	path, err := d.MachineFile()
	if err != nil {
		return roster.Push{}, err
	}
	c, err := rostertree.ReadMachine(path)
	if errors.Is(err, kernelspec.ErrNoMachineFile) {
		return roster.Push{}, nil
	}
	if err != nil {
		return roster.Push{}, err
	}
	return c.Push, nil
}

// hereWeight is readWeight from the helper's own environment.
func hereWeight(ms []gatefile.Member) weight {
	return readWeight(os.Getenv, ms) //nolint:forbidigo // the helper's door: its environment, as stateFolder reads it
}
