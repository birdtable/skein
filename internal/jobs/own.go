package jobs

// A command that takes its slot itself, through a skein job of its own:
// machine.toml's own names it, so no wrapper is asked for or taken. Where own
// does not, the hook tells an agent to wrap it, and the skein job inside then
// asks for the queue its own wrapper holds. skein knows no tool, so it can't
// tell such a command before it runs; a held run hands its command the slot it
// holds (kspec.EnvJob), and the skein job started inside runs in that slot, for
// a wait would never end, says which line to add (Nested) and keeps a note of
// it, which doctor reads (OwnMissing).

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// keepOwnNote is how long doctor says a note of a command own does not name:
// one that has not run since is told no more.
const keepOwnNote = 30 * 24 * time.Hour

// ownsSlot is whether the command words are one that takes its slot itself: a
// rule of any job's own matches them.
func ownsSlot(jobs map[string]machine.Job, words []string) bool {
	for _, j := range jobs {
		if anyRule(j.Own, words) {
			return true
		}
	}
	return false
}

// slotMark is kspec.EnvJob's value for a run of job name in slot, held by the
// skein job pid: the holder is found by all three, so a process that outlives
// the run, and inherited the variable, is not taken for one inside it.
func slotMark(name string, slot, pid int) string { return fmt.Sprintf("%s/%d/%d", name, slot, pid) }

// around is the holder of the slot mark names, as the slot says it now, and
// false where that run holds it no more.
func around(d paths.Dirs, all map[string]machine.Job, mark string) (Holder, bool) {
	f := strings.Split(mark, "/")
	if len(f) != 3 {
		return Holder{}, false
	}
	j, ok := all[f[0]]
	slot, err := strconv.Atoi(f[1])
	pid, perr := strconv.Atoi(f[2])
	if !ok || err != nil || perr != nil {
		return Holder{}, false
	}
	dir, err := DirOf(d, f[0], j)
	if err != nil {
		return Holder{}, false
	}
	st, err := Read(dir, j.Slots)
	if err != nil {
		return Holder{}, false
	}
	i := slices.IndexFunc(st.Holders, func(h Holder) bool { return h.Slot == slot && h.PID == pid && h.Job == f[0] })
	if i < 0 {
		return Holder{}, false
	}
	return st.Holders[i], true
}

// Nested is the slot skein job name runs in where it was started inside a run
// that holds one of the same queue, and what it says of it; nil and "" elsewhere,
// where it asks for its own. mark is kspec.EnvJob's value. The slot stays its
// holder's (Held.around). A run inside another queue's slot is no fault: a
// push's gate takes a slot of its own while the push holds one. Where no own
// names the wrapped command, the line to add is said, and kept for doctor.
func Nested(d paths.Dirs, all map[string]machine.Job, name, mark string, now time.Time) (*Held, string) {
	h, ok := around(d, all, mark)
	if !ok || all[h.Job].Queue(h.Job) != all[name].Queue(name) {
		return nil, ""
	}
	in := &Held{Slot: h.Slot, holder: h, around: true}
	said := fmt.Sprintf("this run was started inside skein job %s -- %s, which holds a slot of the queue it needs, so it runs in that slot now. That command takes its slot itself: run it bare, without skein job", h.Job, h.Command)
	if ownsSlot(all, commandWords(h.Command)) {
		return in, said
	}
	n := ownNote{Job: h.Job, Command: h.Command, At: now}
	keepNote(d, n)
	return in, said + ", and " + n.add()
}

// An ownNote is a wrapped command that asked for a slot of its wrapper's queue
// and that no own names.
type ownNote struct {
	Job     string    `json:"job"`
	Command string    `json:"command"` // masked, as the slot holds it
	At      time.Time `json:"at"`
}

// add is what to write in machine.toml for n: the line itself, or for a shell's
// -c, whose script a rule reads by its parts, which rule it takes.
func (n ownNote) add() string {
	if w := commandWords(n.Command); w != nil {
		return fmt.Sprintf("add %s = [%q] to [jobs.%s] in machine.toml", machine.KeyOwn, "Bash("+strings.Join(w, " ")+")", n.Job)
	}
	return fmt.Sprintf("add to %s of [jobs.%s] in machine.toml a Bash(...) rule for the command in it that takes the slot", machine.KeyOwn, n.Job)
}

// commandWords is the words of a holder's command, joined by spaces as a slot
// keeps it, without what leads its program: nil for a chain, and for a shell,
// whose script lost its quotes in the joining.
func commandWords(command string) []string {
	parts, err := gate.Commands(command)
	if err != nil || len(parts) != 1 || len(parts[0]) == 0 {
		return nil
	}
	if sh, _ := gate.Shell(parts[0]); sh != "" {
		return nil
	}
	return parts[0]
}

// notesDir is where the notes are kept, a file a job.
func notesDir(d paths.Dirs) string { return filepath.Join(d.State, paths.MachineScope, "job-own") }

// keepNote keeps n, the last of its job.
func keepNote(d paths.Dirs, n ownNote) {
	if d.State == "" || !nameOK(n.Job) {
		return
	}
	b, err := json.Marshal(n)
	if err != nil {
		return
	}
	if err := os.MkdirAll(notesDir(d), 0o700); err != nil {
		return
	}
	_ = write.File(filepath.Join(notesDir(d), n.Job+".json"), b, write.Mode(0o600)) //nolint:errcheck // the run said it already; the next such run keeps it
}

// OwnMissing is doctor's line for each job of all with a note of a command that
// takes its slot itself and that no own names yet, by name.
func OwnMissing(d paths.Dirs, all map[string]machine.Job, now time.Time) []string {
	if d.State == "" {
		return nil
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(all)) {
		b, err := os.ReadFile(filepath.Join(notesDir(d), name+".json")) //nolint:gosec // a note of skein's own, of a job machine.toml names
		if err != nil {
			continue // no such run, or a note the next one writes again
		}
		var n ownNote
		if json.Unmarshal(b, &n) != nil || n.Job != name || now.Sub(n.At) > keepOwnNote || ownsSlot(all, commandWords(n.Command)) {
			continue
		}
		out = append(out, fmt.Sprintf("jobs.%s: %s takes its slot itself and waited behind its own skein job on %s: %s", name, n.Command, n.At.Local().Format("2 Jan 15:04"), n.add()))
	}
	return out
}
