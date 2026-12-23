package roster

// machine.toml made from its Doc: its values bound to a Machine, a key skein
// does not know and a value of the wrong kind told by line, then the checks.

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// workerKeys are the keys that set a fleet's worker process, which is gone:
// each is read past with a warning of its own, since refusing the file for it
// would take the accounts, guards and jobs beside it out of force.
var workerKeys = []string{"engine.worker_memory", "engine.worker_gc", "engine.worker_profile"} //nolint:gochecknoglobals // a constant set

// BuildMachine makes the machine file doc holds and checks it; doc.Path names
// the file in an error.
//
// A key skein does not know is refused with its line in the security class
// (locked, [guards], [accounts]), as skein.toml's are, and any other is a
// warning, read past; [defaults] is a map, whose keys config checks.
func BuildMachine(doc spec.Doc) (Machine, error) {
	var c Machine
	found, err := spec.Bind(&doc, &c)
	if err != nil {
		return Machine{}, err
	}
	if c.Unknown, err = tellMachine(doc, found); err != nil {
		return Machine{}, err
	}
	if err := c.checkHomes(); err != nil {
		return Machine{}, fmt.Errorf("%s: %w", doc.Path, err)
	}
	if err := c.check(); err != nil {
		return Machine{}, fmt.Errorf("%s: %w", doc.Path, err)
	}
	c.pool()
	if err := c.Launcher.check(); err != nil {
		return Machine{}, fmt.Errorf("%s: %w", doc.Path, err)
	}
	if c.Skein.Path != "" && !filepath.IsAbs(c.Skein.Path) {
		return Machine{}, fmt.Errorf("%s: [skein] path %q is not an absolute path", doc.Path, c.Skein.Path)
	}
	c.Unknown = append(c.Unknown, goingKeys(doc)...)
	return c, nil
}

// tellMachine is what Bind found in doc: the keys to warn of, and an error
// for each value of the wrong kind and each key that is refused.
func tellMachine(doc spec.Doc, found []spec.Finding) ([]keyclass.Unknown, error) {
	var all []told
	for _, x := range found {
		all = append(all, toldOf(doc, x)...)
	}
	slices.SortStableFunc(all, func(a, b told) int { return a.line - b.line })
	var errs []error
	var unknown []keyclass.Unknown
	refuse := func(line int, msg string) { errs = append(errs, fmt.Errorf("%s:%d: %s", doc.Path, line, msg)) }
	for _, t := range all {
		key := strings.Join(t.key, ".")
		if t.wrong != "" {
			refuse(t.line, t.wrong)
			continue
		}
		if key == "guards.account_threshold" {
			refuse(t.line, "guards.account_threshold was removed in v0.1.3; use account_reserve, the share of a window at which every account is full (95 unless set), and delete the old key")
			continue
		}
		if slices.Contains(workerKeys, key) {
			unknown = append(unknown, keyclass.Unknown{Line: t.line, Msg: key + " does nothing any more: a fleet's rounds run inside the Engine. Delete the line."})
			continue
		}
		msg := key + " is not a key skein knows"
		near := nearest.Key(Machine{}, t.key)
		if near != "" {
			msg += ". Did you mean " + near + "?"
		}
		if !namesRuntime(t.key) && keyclass.Refused(t.key, near) {
			refuse(t.line, msg)
			continue
		}
		unknown = append(unknown, keyclass.Unknown{Line: t.line, Msg: msg})
	}
	return unknown, errors.Join(errs...)
}

// namesRuntime is whether key is [runtimes.<name>], a table of a newer skein's,
// for a runtime this one knows. The name is a runtime's and no misspelt key,
// though claude is how claude_ai_skills, a guard's key, begins.
func namesRuntime(key []string) bool {
	return len(key) == 2 && key[0] == "runtimes" && slices.Contains(Runtimes, key[1])
}

// checkHomes is what is wrong with [[accounts.homes]]: one with no label or
// no dir, or a label there twice.
func (c Machine) checkHomes() error {
	seen := map[string]bool{}
	for i, h := range c.Accounts.Homes {
		switch {
		case h.Label == "" || h.Dir == "":
			return fmt.Errorf("accounts.homes[%d] needs a label and a dir", i)
		case seen[h.Label]:
			return fmt.Errorf("accounts.homes label %q is there twice", h.Label)
		}
		seen[h.Label] = true
	}
	return nil
}

// MachineOf is m, the machine file the config tree read: the empty Machine
// where it read none.
func MachineOf(m *Machine) Machine {
	if m == nil {
		return Machine{}
	}
	return *m
}
