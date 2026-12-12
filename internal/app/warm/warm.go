// Package warm is a repo's setup step in an agent's worktree: whether the
// folders it makes (an install) still match the files they come from, and
// how they are made again when they do not: cloned from the warm install
// kept for that hash, or the step run under its job, after which its
// folders are kept for the next worktree. Every program word is the
// roster's (formation.Setup); the clone is the spec.Cloner handed in.
package warm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Hash is the step's key: sha256 over each input, in the order the roster
// lists them, as its path, its size and its bytes, read inside root. A
// missing or unreadable input is an error naming it.
func Hash(root string, inputs []string) (string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }() //nolint:errcheck // a read-only root's close loses nothing
	h := sha256.New()
	for _, in := range inputs {
		if err := hashOne(r, in, h); err != nil {
			return "", fmt.Errorf("input %s: %w", in, err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hashOne writes one input's path, size and bytes into h.
func hashOne(r *os.Root, in string, h io.Writer) error {
	f, err := r.Open(in)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // a read's close loses nothing
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("not a file")
	}
	_, _ = io.WriteString(h, in+"\x00"+strconv.FormatInt(info.Size(), 10)+"\x00") //nolint:errcheck // a hash's Write never fails
	_, err = io.Copy(h, f)
	return err
}

// A Record is what a worktree's outputs were last made from: the inputs'
// hash, when, and each output's modification time once made. An install
// by hand moves an output's time, and the record no longer holds.
type Record struct {
	Hash    string               `json:"hash"`
	Made    time.Time            `json:"made"`
	Outputs map[string]time.Time `json:"outputs"`
}

// RecordFile is where agent's record of repo's step is kept, in its
// folder in skein's state (paths.Dirs.Agent).
func RecordFile(agentDir, repo string) string {
	return filepath.Join(agentDir, "setup", strings.ReplaceAll(repo, "/", "--")+".json")
}

// ReadRecord is the record at path, and false where there is none.
func ReadRecord(path string) (Record, bool, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the path is skein's own, under its state folder
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	var rec Record
	if err := json.Unmarshal(b, &rec); err != nil {
		return Record{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return rec, true, nil
}

// Template is where the warm install for repo at hash is kept, under
// skein's state folder: its outputs, and the file Done once whole.
func Template(state, repo, hash string) string {
	return filepath.Join(state, "setup", strings.ReplaceAll(repo, "/", "--"), hash)
}

// Done is the file a template holds once every output is in it.
const Done = "done"

// What a plan does.
type What int

// Current needs nothing; Clone clones the template; Run runs the step.
const (
	Current What = iota
	Clone
	Run
)

// A Plan is what warm does in one worktree.
type Plan struct {
	What What
	// Root is the worktree, Repo its owner/name, Hash its inputs' key and
	// Template that key's warm install.
	Root, Repo, Hash, Template string
	Step                       formation.Setup
	// Record is where the worktree's record is written.
	Record string
	// Again is a run asked for whatever the record says.
	Again bool
}

// Decide is the plan for the worktree at root: Current while the record
// holds the inputs' hash and each output's time, Clone where the
// template for the hash is whole, and Run otherwise, or with again.
func Decide(state, root, repo, recordFile string, step formation.Setup, again bool) (Plan, error) {
	hash, err := Hash(root, step.Inputs)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{What: Run, Root: root, Repo: repo, Hash: hash, Template: Template(state, repo, hash), Step: step, Record: recordFile, Again: again}
	if again {
		return p, nil
	}
	rec, ok, err := ReadRecord(recordFile)
	if err != nil {
		return Plan{}, err
	}
	if ok && Holds(rec, root, hash, step.Outputs) {
		p.What = Current
		return p, nil
	}
	if _, err := os.Stat(filepath.Join(p.Template, Done)); err == nil {
		p.What = Clone
	}
	return p, nil
}

// Holds is whether rec says root's outputs were made from hash and none
// was made again since.
func Holds(rec Record, root, hash string, outputs []string) bool {
	if rec.Hash != hash {
		return false
	}
	for _, out := range outputs {
		info, err := os.Stat(filepath.Join(root, out))
		if err != nil || !info.ModTime().Equal(rec.Outputs[out]) {
			return false
		}
	}
	return true
}

// Short is a hash as a line says it.
func Short(hash string) string { return hash[:min(12, len(hash))] }

// Line is what the plan does, in a line.
func (p Plan) Line() string {
	switch p.What {
	case Current:
		return fmt.Sprintf("%s is current: made from inputs %s (%s)", strings.Join(p.Step.Outputs, ", "), Short(p.Hash), strings.Join(p.Step.Inputs, ", "))
	case Clone:
		return fmt.Sprintf("clone %s from the warm install for inputs %s, in place of what is there", strings.Join(p.Step.Outputs, ", "), Short(p.Hash))
	}
	how := "in no slot"
	if p.Step.Job != "" {
		how = "under skein job " + p.Step.Job
	}
	return fmt.Sprintf("run %s in %s %s, for inputs %s, then keep %s as their warm install", strings.Join(p.Step.Run, " "), p.Root, how, Short(p.Hash), strings.Join(p.Step.Outputs, ", "))
}

// A Runner runs argv in dir under job's slot ("" for none), and is its
// exit code.
type Runner func(ctx context.Context, dir, job string, argv []string) (int, error)

// Apply does p: a clone that the disk can't make runs the step instead.
// After a run, the outputs are kept as the hash's warm install unless
// one is there or the disk can't clone. The record is written last, so
// a step that fails leaves none.
func Apply(ctx context.Context, p Plan, c spec.Cloner, run Runner, now func() time.Time) (string, error) {
	said := ""
	switch p.What {
	case Current:
		return p.Line(), nil
	case Clone:
		err := cloneIn(ctx, p, c)
		if err == nil {
			said = p.Line()
			break
		}
		if !errors.Is(err, spec.ErrNoClone) {
			return "", err
		}
		p.What = Run
		fallthrough
	case Run:
		code, err := run(ctx, p.Root, p.Step.Job, p.Step.Run)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", fmt.Errorf("%s ended %d: the outputs are as it left them, and no warm install is kept", strings.Join(p.Step.Run, " "), code)
		}
		said = p.Line() + "; " + keep(ctx, p, c)
	}
	return said, record(p, now())
}

// cloneIn puts each output's clone from the template in place of root's.
func cloneIn(ctx context.Context, p Plan, c spec.Cloner) error {
	for _, out := range p.Step.Outputs {
		dst := filepath.Join(p.Root, out)
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
		if err := c.Clone(ctx, filepath.Join(p.Template, out), dst); err != nil {
			return err
		}
	}
	return nil
}

// keep makes the outputs the hash's warm install, and says how it went:
// one already whole is left, and a disk that can't clone keeps none.
func keep(ctx context.Context, p Plan, c spec.Cloner) string {
	if _, err := os.Stat(filepath.Join(p.Template, Done)); err == nil && !p.Again {
		return "the warm install for these inputs is kept already"
	}
	part := fmt.Sprintf("%s.part-%d", p.Template, os.Getpid())
	err := keepIn(ctx, p, c, part)
	if err == nil {
		err = swap(part, p.Template)
	}
	_ = os.RemoveAll(part) //nolint:errcheck // a part left over is the next keep's to remove
	switch {
	case errors.Is(err, spec.ErrNoClone):
		return "no warm install kept: this disk makes no copy-on-write clone, so each worktree runs the step itself"
	case err != nil:
		return fmt.Sprintf("no warm install kept: %v", err)
	}
	return "kept as the warm install for inputs " + Short(p.Hash)
}

// keepIn clones each output into part, a folder of its own, and marks it whole.
func keepIn(ctx context.Context, p Plan, c spec.Cloner, part string) error {
	if err := os.RemoveAll(part); err != nil {
		return err
	}
	if err := os.MkdirAll(part, 0o750); err != nil {
		return err
	}
	for _, out := range p.Step.Outputs {
		to := filepath.Join(part, out)
		if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
			return err
		}
		if err := c.Clone(ctx, filepath.Join(p.Root, out), to); err != nil {
			return err
		}
	}
	return write.File(filepath.Join(part, Done), []byte(p.Hash+"\n"), write.Mode(0o600))
}

// swap puts part where the template goes, the one there before removed.
func swap(part, template string) error {
	if err := os.RemoveAll(template); err != nil {
		return err
	}
	return os.Rename(part, template)
}

// record writes the worktree's record: the hash, and each output's time now.
func record(p Plan, now time.Time) error {
	rec := Record{Hash: p.Hash, Made: now.UTC(), Outputs: map[string]time.Time{}}
	for _, out := range p.Step.Outputs {
		info, err := os.Stat(filepath.Join(p.Root, out))
		if err != nil {
			return fmt.Errorf("%s made no %s: %w", strings.Join(p.Step.Run, " "), out, err)
		}
		rec.Outputs[out] = info.ModTime()
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.Record), 0o750); err != nil {
		return err
	}
	return write.File(p.Record, b, write.Mode(0o600))
}
