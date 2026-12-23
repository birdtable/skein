package roster

// The keys that say what a job's commands do with its slot: the commands that
// take it themselves (own), and the ones too quick to need it (quick, less
// quick_except). Their names are here and in Job's toml tags alone, and a test
// holds the two together, so a rename is these lines and those tags.

import (
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The keys, as machine.toml writes them.
const (
	KeyOwn         = "own"
	KeyQuick       = "quick"
	KeyQuickExcept = "quick_except"
)

// keyQuickPackages counted a go test's packages. It is read for one release
// more, and QuickPackages, its notice and jobs' quickpackages.go go with it.
const (
	keyQuickPackages     = "quick_packages"
	quickPackagesRefused = "v0.7"
)

// slotRules are j's patterns that are not commands or except, by their key.
func (j Job) slotRules() map[string][]string {
	return map[string][]string{KeyOwn: j.Own, KeyQuick: j.Quick, KeyQuickExcept: j.QuickExcept}
}

// checkSlotRules is what is wrong with job name's own, quick and quick_except:
// an entry that is no Bash(...) rule, and a quick_except with no quick to leave
// anything out of.
func checkSlotRules(name string, j Job) []error {
	var errs []error
	if len(j.QuickExcept) > 0 && len(j.Quick) == 0 {
		errs = append(errs, fmt.Errorf("jobs.%s: %s leaves out of %s, and the job has none", name, KeyQuickExcept, KeyQuick))
	}
	rules := j.slotRules()
	for _, key := range []string{KeyOwn, KeyQuick, KeyQuickExcept} {
		for _, r := range rules[key] {
			if err := bashRule(r); err != nil {
				errs = append(errs, fmt.Errorf("jobs.%s.%s: %w", name, key, err))
			}
		}
	}
	return errs
}

// goingKeys are the keys of doc, machine.toml, that a coming release refuses,
// each at its line with what to write instead: check and doctor say them
// beside the keys skein does not know.
func goingKeys(doc spec.Doc) []keyclass.Unknown {
	jobs, _ := doc.Root.Get("jobs")
	if jobs.Table == nil {
		return nil
	}
	var out []keyclass.Unknown
	for _, job := range jobs.Table.Entries {
		v, ok := job.Value.Table.Get(keyQuickPackages)
		if !ok {
			continue
		}
		out = append(out, keyclass.Unknown{Line: v.Line, Msg: fmt.Sprintf("jobs.%s.%s is still read, and refused from %s: name the job's quick commands in %s, and those it must not hold in %s, as Bash(...) rules",
			job.Key, keyQuickPackages, quickPackagesRefused, KeyQuick, KeyQuickExcept)})
	}
	slices.SortFunc(out, func(a, b keyclass.Unknown) int { return a.Line - b.Line })
	return out
}
